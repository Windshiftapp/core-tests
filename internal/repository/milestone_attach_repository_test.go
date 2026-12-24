package repository

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"testing"

	"windshift/internal/database"
	"windshift/internal/models"
	"windshift/internal/testutils"
)

func newMilestoneAttachTestDB(t *testing.T) database.Database {
	t.Helper()
	dsn := fmt.Sprintf("file:msattach-%s?mode=memory&cache=shared", strings.ReplaceAll(t.Name(), "/", "_"))
	db, err := database.NewSQLiteDB(dsn)
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })

	stmts := []string{
		`CREATE TABLE workspaces (id INTEGER PRIMARY KEY, name TEXT, key TEXT)`,
		`CREATE TABLE items (
			id INTEGER PRIMARY KEY,
			workspace_id INTEGER NOT NULL,
			title TEXT DEFAULT ''
		)`,
		`CREATE TABLE milestones (
			id INTEGER PRIMARY KEY,
			name TEXT NOT NULL,
			description TEXT DEFAULT '',
			target_date TEXT,
			status TEXT NOT NULL DEFAULT 'planning',
			category_id INTEGER,
			is_global INTEGER NOT NULL DEFAULT 1,
			workspace_id INTEGER,
			created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
			updated_at DATETIME DEFAULT CURRENT_TIMESTAMP
		)`,
		`CREATE TABLE item_milestones (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			item_id INTEGER NOT NULL,
			milestone_id INTEGER NOT NULL,
			created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
			UNIQUE(item_id, milestone_id)
		)`,
		`INSERT INTO workspaces (id, name, key) VALUES (1, 'ws', 'WS')`,
		`INSERT INTO items (id, workspace_id, title) VALUES (1, 1, 'a'), (2, 1, 'b')`,
		`INSERT INTO milestones (id, name) VALUES (10, 'Alpha'), (11, 'Beta'), (12, 'Gamma')`,
	}
	for _, s := range stmts {
		if _, err := db.Exec(s); err != nil {
			t.Fatalf("exec %q: %v", s, err)
		}
	}
	return db
}

func TestReplaceItemMilestones_SetsAndDiffs(t *testing.T) {
	db := newMilestoneAttachTestDB(t)
	r := NewMilestoneAttachRepository(db)

	// Initially empty.
	got, err := r.ListForItem(1)
	if err != nil {
		t.Fatalf("ListForItem: %v", err)
	}
	if len(got) != 0 {
		t.Fatalf("expected empty list, got %d entries", len(got))
	}

	// Replace with [10, 11].
	if err := r.ReplaceItemMilestones(1, []int{10, 11}); err != nil {
		t.Fatalf("ReplaceItemMilestones: %v", err)
	}
	got, _ = r.ListForItem(1)
	if len(got) != 2 {
		t.Fatalf("expected 2 entries, got %d", len(got))
	}

	// Replace with just [10] — milestone 11 should disappear.
	if err := r.ReplaceItemMilestones(1, []int{10}); err != nil {
		t.Fatalf("ReplaceItemMilestones (shrink): %v", err)
	}
	got, _ = r.ListForItem(1)
	if len(got) != 1 || got[0].ID != 10 {
		t.Fatalf("expected only milestone 10, got %+v", got)
	}

	// Empty slice clears.
	if err := r.ReplaceItemMilestones(1, []int{}); err != nil {
		t.Fatalf("ReplaceItemMilestones (clear): %v", err)
	}
	got, _ = r.ListForItem(1)
	if len(got) != 0 {
		t.Fatalf("expected empty after clear, got %d entries", len(got))
	}
}

func TestAddRemoveItemMilestone(t *testing.T) {
	db := newMilestoneAttachTestDB(t)
	r := NewMilestoneAttachRepository(db)

	if err := r.AddItemMilestone(1, 10); err != nil {
		t.Fatalf("AddItemMilestone: %v", err)
	}
	// Adding the same pair again must surface ErrDuplicateEntry.
	if err := r.AddItemMilestone(1, 10); err != ErrDuplicateEntry {
		t.Fatalf("expected ErrDuplicateEntry, got %v", err)
	}
	if err := r.RemoveItemMilestone(1, 10); err != nil {
		t.Fatalf("RemoveItemMilestone: %v", err)
	}
	got, _ := r.ListForItem(1)
	if len(got) != 0 {
		t.Fatalf("expected empty after remove, got %d entries", len(got))
	}
	// Removing again is a silent no-op.
	if err := r.RemoveItemMilestone(1, 10); err != nil {
		t.Fatalf("RemoveItemMilestone idempotent: %v", err)
	}
}

func TestLoadForItems_BulkPopulate(t *testing.T) {
	db := newMilestoneAttachTestDB(t)
	r := NewMilestoneAttachRepository(db)

	if err := r.ReplaceItemMilestones(1, []int{10, 12}); err != nil {
		t.Fatalf("seed item 1: %v", err)
	}
	if err := r.ReplaceItemMilestones(2, []int{11}); err != nil {
		t.Fatalf("seed item 2: %v", err)
	}

	items := []models.Item{{ID: 1}, {ID: 2}}
	if err := r.LoadForItems(items); err != nil {
		t.Fatalf("LoadForItems: %v", err)
	}
	if len(items[0].Milestones) != 2 {
		t.Fatalf("item 1: expected 2 milestones, got %d", len(items[0].Milestones))
	}
	if len(items[1].Milestones) != 1 || items[1].Milestones[0].ID != 11 {
		t.Fatalf("item 2: unexpected milestones %+v", items[1].Milestones)
	}
}

// Callers that own a transaction (item creation, update, move) attach through
// the Tx form, so a duplicate must stay a no-op instead of aborting the work.
func TestAddRemoveItemMilestoneTxKeepsTransactionUsable(t *testing.T) {
	db := newMilestoneAttachTestDB(t)
	r := NewMilestoneAttachRepository(db)

	tx, err := db.Begin()
	if err != nil {
		t.Fatalf("begin: %v", err)
	}
	defer func() { _ = tx.Rollback() }()

	inserted, err := r.AddItemMilestoneTx(tx, 1, 10)
	if err != nil || !inserted {
		t.Fatalf("first attach = %v, %v; want inserted", inserted, err)
	}
	inserted, err = r.AddItemMilestoneTx(tx, 1, 10)
	if err != nil || inserted {
		t.Fatalf("duplicate attach = %v, %v; want no-op without error", inserted, err)
	}
	inserted, err = r.AddItemMilestoneTx(tx, 1, 11)
	if err != nil || !inserted {
		t.Fatalf("attach after duplicate = %v, %v; want inserted", inserted, err)
	}

	removed, err := r.RemoveItemMilestoneTx(tx, 1, 11)
	if err != nil || !removed {
		t.Fatalf("remove = %v, %v; want removed", removed, err)
	}
	removed, err = r.RemoveItemMilestoneTx(tx, 1, 11)
	if err != nil || removed {
		t.Fatalf("second remove = %v, %v; want no-op without error", removed, err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatalf("commit: %v", err)
	}

	got, err := r.ListForItem(1)
	if err != nil {
		t.Fatalf("ListForItem: %v", err)
	}
	if len(got) != 1 || got[0].ID != 10 {
		t.Fatalf("attached milestones %+v, want only 10", got)
	}

	// The Tx form joins the caller's transaction: an uncommitted attach is gone.
	tx, err = db.Begin()
	if err != nil {
		t.Fatalf("begin second: %v", err)
	}
	if _, err := r.AddItemMilestoneTx(tx, 1, 12); err != nil {
		t.Fatalf("attach inside rolled-back tx: %v", err)
	}
	if err := tx.Rollback(); err != nil && !errors.Is(err, sql.ErrTxDone) {
		t.Fatalf("rollback: %v", err)
	}
	got, err = r.ListForItem(1)
	if err != nil {
		t.Fatalf("ListForItem after rollback: %v", err)
	}
	if len(got) != 1 || got[0].ID != 10 {
		t.Fatalf("attached milestones after rollback %+v, want only 10", got)
	}
}

// A workspace move drops the milestones of the workspace it leaves and keeps
// global memberships, on the moved item only.
func TestRemoveWorkspaceMilestonesTxKeepsGlobalMemberships(t *testing.T) {
	db := newMilestoneAttachTestDB(t)
	r := NewMilestoneAttachRepository(db)
	ctx := context.Background()

	if _, err := db.ExecWrite(`INSERT INTO milestones (id, name, is_global, workspace_id) VALUES (13, 'Delta', false, 1)`); err != nil {
		t.Fatalf("insert workspace milestone: %v", err)
	}
	if err := r.ReplaceItemMilestones(1, []int{10, 13}); err != nil {
		t.Fatalf("seed item 1: %v", err)
	}
	if err := r.ReplaceItemMilestones(2, []int{13}); err != nil {
		t.Fatalf("seed item 2: %v", err)
	}

	tx, err := db.Begin()
	if err != nil {
		t.Fatalf("begin: %v", err)
	}
	defer func() { _ = tx.Rollback() }()
	if err := r.RemoveWorkspaceMilestonesTx(ctx, tx, 1); err != nil {
		t.Fatalf("RemoveWorkspaceMilestonesTx: %v", err)
	}
	if err := r.RemoveWorkspaceMilestonesTx(ctx, tx, 1); err != nil {
		t.Fatalf("RemoveWorkspaceMilestonesTx idempotent: %v", err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatalf("commit: %v", err)
	}

	got, err := r.ListForItem(1)
	if err != nil {
		t.Fatalf("ListForItem: %v", err)
	}
	if len(got) != 1 || got[0].ID != 10 {
		t.Fatalf("item 1 milestones %+v, want only the global milestone", got)
	}
	got, err = r.ListForItem(2)
	if err != nil {
		t.Fatalf("ListForItem: %v", err)
	}
	if len(got) != 1 || got[0].ID != 13 {
		t.Fatalf("item 2 milestones %+v, want its workspace milestone untouched", got)
	}
}

// The join writes run on both engines through the real schema, so PostgreSQL
// gets the same coverage as the minimal SQLite fixture above.
func TestMilestoneAttachRepositoryTransactionPaths(t *testing.T) {
	tdb := testutils.CreateTestDB(t, true)
	repo := NewMilestoneAttachRepository(tdb)
	ctx := context.Background()

	workspaceID := testutils.InsertID(t, tdb, `
		INSERT INTO workspaces (name, key, description, active, is_personal, created_at, updated_at)
		VALUES ('Milestone repo', 'MSR', '', TRUE, FALSE, CURRENT_TIMESTAMP, CURRENT_TIMESTAMP)`)
	itemID := testutils.InsertID(t, tdb, `
		INSERT INTO items (workspace_id, workspace_item_number, title, frac_index)
		VALUES (?, 1, 'Milestone target', 'a0')`, workspaceID)
	globalID := testutils.InsertID(t, tdb, `
		INSERT INTO milestones (name, description, status, is_global)
		VALUES ('Global goal', '', 'planning', TRUE)`)
	localID := testutils.InsertID(t, tdb, `
		INSERT INTO milestones (name, description, status, is_global, workspace_id)
		VALUES ('Workspace goal', '', 'planning', FALSE, ?)`, workspaceID)

	replace := func(ids []int) {
		t.Helper()
		tx, err := tdb.Begin()
		if err != nil {
			t.Fatalf("begin replace: %v", err)
		}
		if err := repo.ReplaceItemMilestonesTx(ctx, tx, itemID, ids); err != nil {
			t.Fatalf("ReplaceItemMilestonesTx: %v", err)
		}
		if err := tx.Commit(); err != nil {
			t.Fatalf("commit replace: %v", err)
		}
	}
	attached := func() []int {
		t.Helper()
		ids, err := repo.MilestoneIDsForItem(itemID)
		if err != nil {
			t.Fatalf("MilestoneIDsForItem: %v", err)
		}
		return ids
	}

	replace([]int{localID, globalID})
	if got := attached(); len(got) != 2 {
		t.Fatalf("attached milestones %v, want both", got)
	}

	// A duplicate attach reports no insert and leaves the transaction usable.
	tx, err := tdb.Begin()
	if err != nil {
		t.Fatalf("begin add: %v", err)
	}
	if inserted, err := repo.AddItemMilestoneTx(tx, itemID, globalID); err != nil || inserted {
		t.Fatalf("duplicate attach = %v, %v; want no-op", inserted, err)
	}
	if removed, err := repo.RemoveItemMilestoneTx(tx, itemID, localID); err != nil || !removed {
		t.Fatalf("remove local = %v, %v; want removed", removed, err)
	}
	if removed, err := repo.RemoveItemMilestoneTx(tx, itemID, localID); err != nil || removed {
		t.Fatalf("second remove = %v, %v; want no-op", removed, err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatalf("commit add/remove: %v", err)
	}

	// The workspace clear drops the workspace milestone and keeps the global one.
	replace([]int{localID, globalID})
	tx, err = tdb.Begin()
	if err != nil {
		t.Fatalf("begin clear: %v", err)
	}
	if err := repo.RemoveWorkspaceMilestonesTx(ctx, tx, itemID); err != nil {
		t.Fatalf("RemoveWorkspaceMilestonesTx: %v", err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatalf("commit clear: %v", err)
	}
	if got := attached(); len(got) != 1 || got[0] != globalID {
		t.Fatalf("attached milestones after workspace clear %v, want only the global milestone", got)
	}
}
