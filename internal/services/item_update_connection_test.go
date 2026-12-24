//go:build test

package services

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"testing"

	"windshift/internal/database"
	"windshift/internal/testutils"
)

func TestItemUpdatesUseOwnedConnection(t *testing.T) {
	for _, mode := range []string{"bulk", "single", "caller"} {
		t.Run(mode, func(t *testing.T) {
			tdb := testutils.CreateTestDBWithReadConns(t, true, 1)
			t.Cleanup(func() { _ = tdb.Close() })
			base := tdb.GetDatabase()
			workspaceID := int(testutils.InsertID(t, base, `INSERT INTO workspaces (name, key) VALUES ('Updates', 'UPD')`))
			created, err := CreateItem(base, ItemCreationParams{WorkspaceID: workspaceID, Title: "Before", CreatorID: intPtr(1)})
			if err != nil {
				t.Fatal(err)
			}
			var originalHistory int
			if err := base.QueryRow(`SELECT COUNT(*) FROM item_history WHERE item_id = ? AND field_name IN ('title', 'priority_id')`, created).Scan(&originalHistory); err != nil {
				t.Fatal(err)
			}
			guard := &testutils.TransactionPoolGuard{Database: base}
			service := NewItemUpdateService(guard)
			permissions, err := NewPermissionService(base, PermissionCacheConfig{})
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = permissions.Close() })
			service.WithPermissionService(permissions)
			fields := map[string]any{"title": "After", "priority_id": 1, "assignee_id": 1}
			wantPriority := 1
			if mode == "bulk" {
				_, err = service.BulkPatchItems(context.Background(), BulkPatchItemsRequest{
					Patches: []BulkItemPatch{{ItemID: int(created), Fields: fields}}, UserID: 1,
					AuthorizeWorkspace: func(id int) (bool, error) {
						var exists bool
						err := guard.QueryRow(`SELECT EXISTS(SELECT 1 FROM workspaces WHERE id = ?)`, id).Scan(&exists)
						return exists, err
					},
				})
			} else if mode == "single" {
				_, err = service.UpdateItem(UpdateItemRequest{ItemID: int(created), UpdateData: fields, UserID: 1})
			} else {
				tx, txErr := guard.BeginTx(t.Context(), nil)
				if txErr != nil {
					t.Fatal(txErr)
				}
				defer func() { _ = tx.Rollback() }()
				wantPriority = 99999
				if _, err := tx.Exec(`INSERT INTO priorities (id, name, sort_order) VALUES (?, 'Uncommitted', 99)`, wantPriority); err != nil {
					t.Fatal(err)
				}
				fields["priority_id"] = wantPriority
				err = service.ApplyFieldsInTx(t.Context(), tx, int(created), fields, 1)
				if err == nil {
					err = tx.Commit()
				}
			}
			if err != nil {
				t.Fatalf("%s update must not acquire from its outer pool: %v", mode, err)
			}
			assertUpdatedItemConnectionState(t, base, int(created), originalHistory, wantPriority)
		})
	}
}

func TestBulkUpdateCancellationReleasesOwnedConnection(t *testing.T) {
	tdb := testutils.CreateTestDBWithReadConns(t, true, 1)
	t.Cleanup(func() { _ = tdb.Close() })
	base := tdb.GetDatabase()
	workspaceID := int(testutils.InsertID(t, base, `INSERT INTO workspaces (name, key) VALUES ('Cancel', 'CANCEL')`))
	itemID, err := CreateItem(base, ItemCreationParams{WorkspaceID: workspaceID, Title: "Before", CreatorID: intPtr(1)})
	if err != nil {
		t.Fatal(err)
	}
	secondID, err := CreateItem(base, ItemCreationParams{WorkspaceID: workspaceID, Title: "Other", CreatorID: intPtr(1)})
	if err != nil {
		t.Fatal(err)
	}
	var initialHistory int
	if err := base.QueryRow(`SELECT COUNT(*) FROM item_history WHERE item_id = ?`, itemID).Scan(&initialHistory); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	entered := make(chan struct{})
	guard := &testutils.TransactionPoolGuard{Database: base, BeforeTxQuery: func(ctx context.Context, query string) {
		if strings.Contains(query, "SELECT EXISTS(SELECT 1 FROM priorities") {
			close(entered)
			<-ctx.Done()
		}
	}}
	service := NewItemUpdateService(guard)
	request := BulkPatchItemsRequest{
		Patches: []BulkItemPatch{
			{ItemID: int(itemID), Fields: map[string]any{"title": "After"}},
			{ItemID: int(secondID), Fields: map[string]any{"priority_id": 1}},
		},
		UserID: 1, AuthorizeWorkspace: func(int) (bool, error) { return true, nil },
	}
	done := make(chan error, 1)
	go func() { _, err := service.BulkPatchItems(ctx, request); done <- err }()
	select {
	case <-entered:
	case err := <-done:
		t.Fatalf("update returned before the cancellable validation query: %v", err)
	case <-t.Context().Done():
		t.Fatal("validation never reached its query")
	}
	cancel()
	err = <-done
	if !errors.Is(err, context.Canceled) && !errors.Is(err, sql.ErrTxDone) {
		t.Fatalf("cancelled update error = %v, want cancellation or rolled-back transaction", err)
	}
	guard.BeforeTxQuery = nil
	var title string
	var history int
	if err := base.QueryRow(`SELECT title FROM items WHERE id = ?`, itemID).Scan(&title); err != nil {
		t.Fatal(err)
	}
	if err := base.QueryRow(`SELECT COUNT(*) FROM item_history WHERE item_id = ?`, itemID).Scan(&history); err != nil {
		t.Fatal(err)
	}
	if title != "Before" || history != initialHistory {
		t.Fatalf("cancelled update persisted title=%q history=%d, want Before/%d", title, history, initialHistory)
	}
	if _, err := service.BulkPatchItems(t.Context(), request); err != nil {
		t.Fatalf("next update must acquire the released connection: %v", err)
	}
}

func TestBulkUpdateRejectsWorkspaceChangeAfterAuthorization(t *testing.T) {
	tdb := testutils.CreateTestDBWithReadConns(t, true, 1)
	t.Cleanup(func() { _ = tdb.Close() })
	db := tdb.GetDatabase()
	workspaceID := int(testutils.InsertID(t, db, `INSERT INTO workspaces (name, key) VALUES ('Allowed', 'ALLOW')`))
	otherID := int(testutils.InsertID(t, db, `INSERT INTO workspaces (name, key) VALUES ('Denied', 'DENY')`))
	itemID, err := CreateItem(db, ItemCreationParams{WorkspaceID: workspaceID, Title: "Before"})
	if err != nil {
		t.Fatal(err)
	}
	_, err = NewItemUpdateService(db).BulkPatchItems(t.Context(), BulkPatchItemsRequest{
		Patches: []BulkItemPatch{{ItemID: int(itemID), Fields: map[string]any{"title": "Forbidden"}}},
		AuthorizeWorkspace: func(id int) (bool, error) {
			if id != workspaceID {
				t.Fatalf("authorization called for workspace %d, want %d", id, workspaceID)
			}
			_, err := db.ExecWrite(`UPDATE items SET workspace_id = ? WHERE id = ?`, otherID, itemID)
			return true, err
		},
	})
	if !errors.Is(err, ErrBulkItemForbidden) {
		t.Fatalf("changed workspace error = %v, want ErrBulkItemForbidden", err)
	}
	var title string
	if err := db.QueryRow(`SELECT title FROM items WHERE id = ?`, itemID).Scan(&title); err != nil || title != "Before" {
		t.Fatalf("denied update title=%q error=%v, want Before", title, err)
	}
}

func TestIterationCompletionUsesOwnedConnection(t *testing.T) {
	tdb := testutils.CreateTestDBWithReadConns(t, true, 1)
	t.Cleanup(func() { _ = tdb.Close() })
	base := tdb.GetDatabase()
	fixture := seedBulkFixtureInDB(t, base, 2)
	guard := &testutils.TransactionPoolGuard{Database: base}
	result, err := NewIterationCompletionService(guard).Complete(t.Context(), CompleteIterationRequest{
		IterationID: fixture.sourceID, TargetIterationID: &fixture.targetID, UserID: fixture.userID,
		AuthorizeWorkspace: func(id int) (bool, error) {
			var exists bool
			err := guard.QueryRow(`SELECT EXISTS(SELECT 1 FROM workspaces WHERE id = ?)`, id).Scan(&exists)
			return exists, err
		},
	})
	if err != nil {
		t.Fatalf("completion must not acquire its outer pool: %v", err)
	}
	if result.MovedCount != 2 || result.Status != "completed" {
		t.Fatalf("completion = %+v", result)
	}
	var moved int
	if err := base.QueryRow(`SELECT COUNT(*) FROM items WHERE iteration_id = ?`, fixture.targetID).Scan(&moved); err != nil || moved != 2 {
		t.Fatalf("moved = %d, error = %v", moved, err)
	}
}

func TestIterationCompletionRejectsScopeChangeAfterAuthorization(t *testing.T) {
	for _, scope := range []string{"workspace", "global"} {
		t.Run(scope, func(t *testing.T) {
			tdb := testutils.CreateTestDBWithReadConns(t, true, 1)
			t.Cleanup(func() { _ = tdb.Close() })
			base := tdb.GetDatabase()
			fixture := seedBulkFixtureInDB(t, base, 2)
			otherID := testutils.InsertID(t, base, `INSERT INTO workspaces (name, key) VALUES ('Other', 'OTHER')`)
			guard := &testutils.TransactionPoolGuard{Database: base, BeforeBegin: func() error {
				var err error
				if scope == "workspace" {
					_, err = base.ExecWrite(`UPDATE iterations SET workspace_id = ? WHERE id = ?`, otherID, fixture.sourceID)
				} else {
					_, err = base.ExecWrite(`UPDATE iterations SET is_global = true, workspace_id = NULL WHERE id = ?`, fixture.sourceID)
				}
				return err
			}}
			globalCalls := 0
			_, err := NewIterationCompletionService(guard).Complete(t.Context(), CompleteIterationRequest{
				IterationID: fixture.sourceID, TargetIterationID: &fixture.targetID, UserID: fixture.userID,
				AuthorizeWorkspace: func(id int) (bool, error) { return id == fixture.workspaceID, nil },
				AuthorizeGlobal:    func() (bool, error) { globalCalls++; return true, nil },
			})
			if !errors.Is(err, ErrIterationCompletionForbidden) || globalCalls != 0 {
				t.Fatalf("scope change error=%v global calls=%d, want forbidden/0", err, globalCalls)
			}
			var status string
			if err := base.QueryRow(`SELECT status FROM iterations WHERE id = ?`, fixture.sourceID).Scan(&status); err != nil || status != "active" {
				t.Fatalf("iteration status=%q error=%v", status, err)
			}
			var moved int
			if err := base.QueryRow(`SELECT COUNT(*) FROM items WHERE iteration_id = ?`, fixture.targetID).Scan(&moved); err != nil || moved != 0 {
				t.Fatalf("denied completion moved=%d error=%v", moved, err)
			}
		})
	}
}

func assertUpdatedItemConnectionState(t *testing.T, db database.Database, itemID, originalHistory, wantPriority int) {
	t.Helper()
	var title string
	var priority int
	if err := db.QueryRow(`SELECT title, priority_id FROM items WHERE id = ?`, itemID).Scan(&title, &priority); err != nil {
		t.Fatal(err)
	}
	if title != "After" || priority != wantPriority {
		t.Fatalf("persisted item = (%q, %d), want (After, %d)", title, priority, wantPriority)
	}
	var changes int
	if err := db.QueryRow(`SELECT COUNT(*) FROM item_history WHERE item_id = ? AND field_name IN ('title', 'priority_id')`, itemID).Scan(&changes); err != nil {
		t.Fatal(err)
	}
	if changes != originalHistory+2 {
		t.Fatalf("changed-field history = %d, want %d", changes, originalHistory+2)
	}
}
