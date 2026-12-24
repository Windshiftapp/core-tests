//go:build test

package services

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"testing"

	"windshift/internal/database"
	"windshift/internal/testutils"
)

// TestItemDetailReadLoadsOnce is the WI-2289 regression guard. The v2 single
// GET used to read the same joined detail twice and attach milestones three
// times: once while authorizing, once while resolving the effective project,
// and once again while enriching. It must now read the detail once and attach
// milestones once.
func TestItemDetailReadLoadsOnce(t *testing.T) {
	tdb := testutils.CreateTestDB(t, true)
	t.Cleanup(func() { tdb.Close() })
	data := tdb.SeedTestData(t)

	base := tdb.GetDatabase()
	permissions, err := NewPermissionService(base, DefaultPermissionCacheConfig())
	if err != nil {
		t.Fatalf("create permission service: %v", err)
	}
	t.Cleanup(func() { _ = permissions.Close() })

	counting := testutils.CountQueries(base)
	creation := NewItemCreationService(counting, permissions)
	update := NewItemUpdateApplicationService(counting, permissions)
	deletion := NewItemDeletionApplicationService(counting, permissions)
	application := NewItemApplicationService(counting, permissions, creation, update, deletion)
	actor := AuditActor{UserID: data.UserID, Username: "testuser"}

	created, err := application.Create(t.Context(), actor, ItemCreateInput{
		WorkspaceID: data.WorkspaceID,
		Title:       "detail read",
		Description: "body",
	})
	if err != nil {
		t.Fatalf("create item: %v", err)
	}

	counting.ResetQueries()
	item, err := application.GetWithOptions(t.Context(), data.UserID, created.ID, ItemReadOptions{})
	if err != nil {
		t.Fatalf("GetWithOptions: %v", err)
	}
	if item.ID != created.ID {
		t.Fatalf("read item %d, want %d", item.ID, created.ID)
	}

	// The detail projection is unique to itemDetailsSelectBody; the effective
	// project walk also reads items but with a different join set.
	detailReads := counting.CountQueriesContaining("LEFT JOIN customer_organisations co")
	if detailReads != 1 {
		t.Fatalf("detail projection reads = %d, want 1\nqueries:\n%s", detailReads, queryTexts(counting))
	}
	milestoneReads := counting.CountQueriesContaining("FROM item_milestones im")
	if milestoneReads != 1 {
		t.Fatalf("milestone lookups = %d, want 1\nqueries:\n%s", milestoneReads, queryTexts(counting))
	}
}

func queryTexts(counting *testutils.QueryCountingDB) string {
	texts := counting.QueryTexts()
	out := ""
	for i, text := range texts {
		out += fmt.Sprintf("\n--- query %d ---\n%s", i+1, text)
	}
	return out
}

// milestoneFailingDB fails the milestone attach query so a test can prove the
// detail read surfaces the failure instead of returning a partial item.
type milestoneFailingDB struct {
	database.Database
}

func (db *milestoneFailingDB) QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error) {
	if strings.Contains(query, "FROM item_milestones im") {
		return nil, errors.New("milestone lookup unavailable")
	}
	return db.Database.QueryContext(ctx, query, args...)
}

// TestItemDetailPropagatesMilestoneLookupFailure is the companion to the
// query-count guard: a persistent milestone lookup failure must fail the read,
// not return 200 with milestones silently missing.
func TestItemDetailPropagatesMilestoneLookupFailure(t *testing.T) {
	tdb := testutils.CreateTestDB(t, true)
	t.Cleanup(func() { tdb.Close() })
	data := tdb.SeedTestData(t)

	base := tdb.GetDatabase()
	permissions, err := NewPermissionService(base, DefaultPermissionCacheConfig())
	if err != nil {
		t.Fatalf("create permission service: %v", err)
	}
	t.Cleanup(func() { _ = permissions.Close() })

	seed := NewItemApplicationService(base, permissions,
		NewItemCreationService(base, permissions),
		NewItemUpdateApplicationService(base, permissions),
		NewItemDeletionApplicationService(base, permissions),
	)
	actor := AuditActor{UserID: data.UserID, Username: "testuser"}
	created, err := seed.Create(t.Context(), actor, ItemCreateInput{
		WorkspaceID: data.WorkspaceID,
		Title:       "milestone failure",
		Description: "body",
	})
	if err != nil {
		t.Fatalf("create item: %v", err)
	}

	failing := &milestoneFailingDB{Database: base}
	application := NewItemApplicationService(failing, permissions,
		NewItemCreationService(failing, permissions),
		NewItemUpdateApplicationService(failing, permissions),
		NewItemDeletionApplicationService(failing, permissions),
	)
	_, err = application.GetWithOptions(t.Context(), data.UserID, created.ID, ItemReadOptions{})
	if err == nil {
		t.Fatal("GetWithOptions returned no error with a failing milestone lookup")
	}
	if !strings.Contains(err.Error(), "milestone") {
		t.Fatalf("error = %v, want the milestone lookup failure", err)
	}
}

// TestItemDetailReadHonorsRequestCancellation pins the context boundary: the
// detail read must use the request context for the joined detail and milestone
// queries rather than context.Background().
func TestItemDetailReadHonorsRequestCancellation(t *testing.T) {
	tdb := testutils.CreateTestDB(t, true)
	t.Cleanup(func() { tdb.Close() })
	data := tdb.SeedTestData(t)

	base := tdb.GetDatabase()
	permissions, err := NewPermissionService(base, DefaultPermissionCacheConfig())
	if err != nil {
		t.Fatalf("create permission service: %v", err)
	}
	t.Cleanup(func() { _ = permissions.Close() })

	application := NewItemApplicationService(base, permissions,
		NewItemCreationService(base, permissions),
		NewItemUpdateApplicationService(base, permissions),
		NewItemDeletionApplicationService(base, permissions),
	)
	actor := AuditActor{UserID: data.UserID, Username: "testuser"}
	created, err := application.Create(t.Context(), actor, ItemCreateInput{
		WorkspaceID: data.WorkspaceID,
		Title:       "cancelled read",
		Description: "body",
	})
	if err != nil {
		t.Fatalf("create item: %v", err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := application.GetWithOptions(ctx, data.UserID, created.ID, ItemReadOptions{}); !errors.Is(err, context.Canceled) {
		t.Fatalf("error = %v, want context.Canceled", err)
	}
}
