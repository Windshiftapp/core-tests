//go:build test

package database_test

import (
	"testing"

	"windshift/internal/testutils"
)

// TestWorkspaceActivityIndexExists verifies the board recency expression index
// added for WI-2290 is present after a fresh schema init, and that the narrower
// index it supersedes is gone.
func TestWorkspaceActivityIndexExists(t *testing.T) {
	tdb := testutils.CreateTestDB(t, true)
	defer tdb.Close()
	db := tdb.GetDatabase()

	if !indexExists(t, db, "idx_items_workspace_activity_active") {
		t.Fatal("idx_items_workspace_activity_active is missing after schema init")
	}
	if indexExists(t, db, "idx_items_workspace_last_active") {
		t.Fatal("idx_items_workspace_last_active should be replaced by the expression index")
	}
}

// TestWorkspaceActivityIndexMigrationUpgradesExistingDatabase simulates a
// database created before WI-2290: it drops the new index, recreates the old
// one, clears the migration row, and re-runs initialization. The migration
// body must recreate the expression index and drop the superseded one.
func TestWorkspaceActivityIndexMigrationUpgradesExistingDatabase(t *testing.T) {
	tdb := testutils.CreateTestDB(t, true)
	defer tdb.Close()
	db := tdb.GetDatabase()

	if _, err := db.Exec("DROP INDEX IF EXISTS idx_items_workspace_activity_active"); err != nil {
		t.Fatalf("drop activity index: %v", err)
	}
	if _, err := db.Exec("CREATE INDEX IF NOT EXISTS idx_items_workspace_last_active ON items(workspace_id, last_active_at)"); err != nil {
		t.Fatalf("recreate legacy index: %v", err)
	}
	if _, err := db.Exec(`DELETE FROM schema_migrations WHERE version = ?`, "20261129_items_workspace_activity_index"); err != nil {
		t.Fatalf("delete migration row: %v", err)
	}

	if err := db.Initialize(); err != nil {
		t.Fatalf("re-initialize database: %v", err)
	}

	if !indexExists(t, db, "idx_items_workspace_activity_active") {
		t.Fatal("idx_items_workspace_activity_active was not recreated by the upgrade migration")
	}
	if indexExists(t, db, "idx_items_workspace_last_active") {
		t.Fatal("idx_items_workspace_last_active was not dropped by the upgrade migration")
	}
}
