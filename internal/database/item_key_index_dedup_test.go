//go:build test

package database_test

import (
	"fmt"
	"strings"
	"testing"

	"windshift/internal/testutils"
)

const redundantItemKeyIndexesMigration = "20261201_drop_redundant_item_key_indexes"

// TestItemKeyIndexesDroppedOnFreshInstall verifies the explicit
// (workspace_id, workspace_item_number) indexes are gone after a fresh schema
// init on both engines; the table's UNIQUE constraint alone backs the key.
func TestItemKeyIndexesDroppedOnFreshInstall(t *testing.T) {
	tdb := testutils.CreateTestDB(t, true)
	defer tdb.Close()
	db := tdb.GetDatabase()

	for _, name := range []string{
		"idx_items_workspace_item_number",
		"idx_items_workspace_item_number_unique",
	} {
		if indexExists(t, db, name) {
			t.Fatalf("redundant index %s is still present after schema init", name)
		}
	}
}

// TestItemKeyLookupUsesConstraintIndex proves the two-column lookup still
// resolves to the constraint-backed index after the explicit indexes are
// dropped. The table is populated so the planner has stats to choose the
// exact-match index over a workspace-prefix index.
func TestItemKeyLookupUsesConstraintIndex(t *testing.T) {
	tdb := testutils.CreateTestDB(t, true)
	defer tdb.Close()
	db := tdb.GetDatabase()

	planWorkspaceID := seedItemKeyRows(t, tdb, 500)

	plan := explainQueryPlan(t, db,
		"SELECT id FROM items WHERE workspace_id = ? AND workspace_item_number = ?", planWorkspaceID, 1)

	if testutils.IsPostgres() {
		if strings.Contains(plan, "Seq Scan") {
			t.Fatalf("item key lookup falls back to a sequential scan:\n%s", plan)
		}
		if !strings.Contains(plan, "items_workspace_id_workspace_item_number_key") {
			t.Fatalf("item key lookup does not use the constraint index:\n%s", plan)
		}
		return
	}
	if strings.Contains(plan, "SCAN items") {
		t.Fatalf("item key lookup performs a full items scan:\n%s", plan)
	}
	if !strings.Contains(plan, "sqlite_autoindex_items_") {
		t.Fatalf("item key lookup does not use the constraint autoindex:\n%s", plan)
	}
}

// TestItemKeyUniquenessAfterIndexDrop proves dropping the explicit indexes
// keeps the constraint semantics: duplicates within a workspace are rejected
// and the same number is still valid in another workspace.
func TestItemKeyUniquenessAfterIndexDrop(t *testing.T) {
	tdb := testutils.CreateTestDB(t, true)
	defer tdb.Close()
	data := tdb.SeedTestData(t)

	otherWorkspaceID := testutils.InsertID(t, tdb,
		`INSERT INTO workspaces (name, key) VALUES ('Other Workspace', 'OTHER')`)

	if err := insertItemKey(t, tdb, data.WorkspaceID, 7, "0|key-a"); err != nil {
		t.Fatalf("insert first item: %v", err)
	}
	if err := insertItemKey(t, tdb, otherWorkspaceID, 7, "0|key-b"); err != nil {
		t.Fatalf("same item number in another workspace must be allowed: %v", err)
	}
	err := insertItemKey(t, tdb, data.WorkspaceID, 7, "0|key-c")
	if err == nil {
		t.Fatal("duplicate item number in the same workspace was accepted")
	}
	if !strings.Contains(strings.ToLower(err.Error()), "unique") {
		t.Fatalf("duplicate insert error = %v, want a unique-constraint error", err)
	}
}

// TestItemKeyIndexesMigrationUpgradesExistingDatabase recreates the indexes a
// database created before WI-2348 still carries, clears the migration row, and
// re-runs initialization. The migration must drop them while uniqueness stays
// enforced by the table constraint.
func TestItemKeyIndexesMigrationUpgradesExistingDatabase(t *testing.T) {
	tdb := testutils.CreateTestDB(t, true)
	defer tdb.Close()

	seedLegacyItemKeyIndexes(t, tdb)
	if _, err := tdb.Exec(`DELETE FROM schema_migrations WHERE version = ?`, redundantItemKeyIndexesMigration); err != nil {
		t.Fatalf("clear migration row: %v", err)
	}

	if err := tdb.Initialize(); err != nil {
		t.Fatalf("re-run initialization: %v", err)
	}
	if err := tdb.Initialize(); err != nil {
		t.Fatalf("repeat initialization: %v", err)
	}

	db := tdb.GetDatabase()
	for _, name := range []string{
		"idx_items_workspace_item_number",
		"idx_items_workspace_item_number_unique",
	} {
		if indexExists(t, db, name) {
			t.Fatalf("redundant index %s survived the upgrade migration", name)
		}
	}

	data := tdb.SeedTestData(t)
	if err := insertItemKey(t, tdb, data.WorkspaceID, 11, "0|up-a"); err != nil {
		t.Fatalf("insert item after upgrade: %v", err)
	}
	if err := insertItemKey(t, tdb, data.WorkspaceID, 11, "0|up-b"); err == nil {
		t.Fatal("duplicate item number was accepted after the upgrade migration")
	}
}

// TestItemKeyIndexesMigrationFreshInstallStampsWithoutRunning asserts the
// checks report the effect present on a fresh install, so the runner stamps
// the migration instead of trying to drop indexes that never existed.
func TestItemKeyIndexesMigrationFreshInstallStampsWithoutRunning(t *testing.T) {
	fresh := testutils.CreateTestDB(t, true)
	defer fresh.Close()

	migration := findMigration(t, redundantItemKeyIndexesMigration)
	check := migration.CheckSQLite
	if testutils.IsPostgres() {
		check = migration.CheckPostgres
	}
	var applied int
	if err := fresh.QueryRow(check).Scan(&applied); err != nil {
		t.Fatalf("run fresh-install check: %v", err)
	}
	if applied != 1 {
		t.Fatalf("fresh-install check reported %d, want 1 (effect already present)", applied)
	}
	var stamps int
	if err := fresh.QueryRow(`SELECT COUNT(*) FROM schema_migrations WHERE version = ?`, redundantItemKeyIndexesMigration).Scan(&stamps); err != nil {
		t.Fatalf("count migration stamps: %v", err)
	}
	if stamps != 1 {
		t.Fatalf("migration stamps = %d, want 1", stamps)
	}
}

func seedLegacyItemKeyIndexes(t *testing.T, tdb *testutils.TestDB) {
	t.Helper()
	if _, err := tdb.Exec(`CREATE INDEX idx_items_workspace_item_number ON items(workspace_id, workspace_item_number)`); err != nil {
		t.Fatalf("recreate legacy item key index: %v", err)
	}
	if !testutils.IsPostgres() {
		if _, err := tdb.Exec(`CREATE UNIQUE INDEX idx_items_workspace_item_number_unique ON items(workspace_id, workspace_item_number)`); err != nil {
			t.Fatalf("recreate legacy unique item key index: %v", err)
		}
	}
}

func insertItemKey(t *testing.T, tdb *testutils.TestDB, workspaceID, number int, fracIndex string) error {
	t.Helper()
	_, err := tdb.Exec(
		`INSERT INTO items (workspace_id, workspace_item_number, title, frac_index) VALUES (?, ?, 'Key item', ?)`,
		workspaceID, number, fracIndex)
	return err
}

func seedItemKeyRows(t *testing.T, tdb *testutils.TestDB, count int) int {
	t.Helper()
	workspaceID := testutils.InsertID(t, tdb,
		`INSERT INTO workspaces (name, key) VALUES ('Plan Workspace', 'PLAN')`)
	for i := 0; i < count; i++ {
		if err := insertItemKey(t, tdb, workspaceID, i+1, fmt.Sprintf("0|plan%06d", i)); err != nil {
			t.Fatalf("seed item key row %d: %v", i, err)
		}
	}
	if _, err := tdb.Exec(`ANALYZE items`); err != nil {
		t.Fatalf("analyze items: %v", err)
	}
	return workspaceID
}
