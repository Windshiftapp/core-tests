//go:build test

package database_test

import (
	"strings"
	"testing"

	"windshift/internal/testutils"
)

func TestPostgresRankedPageMigrationWidensExistingIndex(t *testing.T) {
	tdb := testutils.CreateTestDB(t, true)
	defer tdb.Close()
	db := tdb.GetDatabase()
	if db.GetDriverName() != "postgres" {
		t.Skip("PostgreSQL INCLUDE index")
	}

	// Simulate the pre-upgrade index with the same name but no item ID.
	for _, stmt := range []string{
		"DROP INDEX idx_items_workspace_frac_index_active",
		"CREATE INDEX idx_items_workspace_frac_index_active ON items(workspace_id, frac_index) WHERE merged_into_item_id IS NULL",
		"DELETE FROM schema_migrations WHERE version = '20261212_postgres_cover_ranked_item_page'",
	} {
		if _, err := db.Exec(stmt); err != nil {
			t.Fatal(err)
		}
	}
	if err := db.Initialize(); err != nil {
		t.Fatalf("upgrade: %v", err)
	}
	var def string
	if err := db.QueryRow(`SELECT indexdef FROM pg_indexes WHERE schemaname = current_schema()
		AND tablename = 'items' AND indexname = 'idx_items_workspace_frac_index_active'`).Scan(&def); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(def, "(workspace_id, frac_index) INCLUDE (id) WHERE (merged_into_item_id IS NULL)") {
		t.Fatalf("upgraded index does not cover ranked active item IDs: %s", def)
	}
}

// TestActiveItemListIndexesExist verifies the active-item list and count
// indexes added for WI-2286 are present after a fresh schema init on both
// engines.
func TestActiveItemListIndexesExist(t *testing.T) {
	tdb := testutils.CreateTestDB(t, true)
	defer tdb.Close()
	db := tdb.GetDatabase()

	for _, name := range []string{
		"idx_items_workspace_id_active",
		"idx_items_workspace_frac_index_active",
	} {
		if !indexExists(t, db, name) {
			t.Fatalf("index %s is missing after schema init", name)
		}
	}
}

// TestActiveItemListIndexesMigrationUpgradesExistingDatabase drops the indexes
// and their migration row to simulate a database created before WI-2286, then
// re-runs initialization. The migration body, not the fresh-install schema,
// must recreate them.
func TestActiveItemListIndexesMigrationUpgradesExistingDatabase(t *testing.T) {
	tdb := testutils.CreateTestDB(t, true)
	defer tdb.Close()
	db := tdb.GetDatabase()

	for _, name := range []string{
		"idx_items_workspace_id_active",
		"idx_items_workspace_frac_index_active",
	} {
		if _, err := db.Exec("DROP INDEX IF EXISTS " + name); err != nil {
			t.Fatalf("drop index %s: %v", name, err)
		}
	}
	if _, err := db.Exec(`DELETE FROM schema_migrations WHERE version = ?`, "20261128_items_active_list_indexes"); err != nil {
		t.Fatalf("delete migration row: %v", err)
	}

	if err := db.Initialize(); err != nil {
		t.Fatalf("re-initialize database: %v", err)
	}

	for _, name := range []string{
		"idx_items_workspace_id_active",
		"idx_items_workspace_frac_index_active",
	} {
		if !indexExists(t, db, name) {
			t.Fatalf("index %s was not recreated by the upgrade migration", name)
		}
	}
}
