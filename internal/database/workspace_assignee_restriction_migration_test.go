//go:build test

package database_test

import (
	"testing"

	"windshift/internal/testutils"
)

// WI-2526: existing installations upgrade to the strict assignee switch by
// running the column-add migration, not by recreating workspaces. Seed a
// pre-20261214 workspaces table, run the catalog, and check the column, its
// default, and the persisted rows.
func TestWorkspaceAssigneeRestrictionMigrationAddsColumn(t *testing.T) {
	tdb := testutils.CreateFreshDB(t, false)
	seedCanonicalSchemaCheckpoint(t, tdb)
	if _, err := tdb.Exec(`CREATE TABLE time_projects (id INTEGER PRIMARY KEY)`); err != nil {
		t.Fatalf("seed time_projects: %v", err)
	}

	legacyWorkspaces := `CREATE TABLE workspaces (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		name TEXT NOT NULL,
		key TEXT UNIQUE NOT NULL,
		description TEXT,
		active BOOLEAN DEFAULT TRUE,
		is_personal BOOLEAN DEFAULT FALSE,
		owner_id INTEGER,
		icon TEXT,
		color TEXT,
		avatar_url TEXT,
		default_view TEXT DEFAULT 'board',
		display_mode TEXT DEFAULT 'default',
		internal_comments_enabled BOOLEAN DEFAULT FALSE,
		is_template BOOLEAN DEFAULT FALSE,
		created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
		updated_at DATETIME DEFAULT CURRENT_TIMESTAMP
	)`
	if testutils.IsPostgres() {
		legacyWorkspaces = `CREATE TABLE workspaces (
			id SERIAL PRIMARY KEY,
			name TEXT NOT NULL,
			key TEXT UNIQUE NOT NULL,
			description TEXT,
			active BOOLEAN DEFAULT true,
			is_personal BOOLEAN DEFAULT false,
			owner_id INTEGER,
			icon TEXT,
			color TEXT,
			avatar_url TEXT,
			default_view TEXT DEFAULT 'board',
			display_mode TEXT DEFAULT 'default',
			internal_comments_enabled BOOLEAN DEFAULT false,
			is_template BOOLEAN DEFAULT false,
			created_at TIMESTAMPTZ DEFAULT CURRENT_TIMESTAMP,
			updated_at TIMESTAMPTZ DEFAULT CURRENT_TIMESTAMP
		)`
	}
	if _, err := tdb.Exec(legacyWorkspaces); err != nil {
		t.Fatalf("seed legacy workspaces: %v", err)
	}
	if _, err := tdb.Exec(`INSERT INTO workspaces (id, name, key) VALUES (1, 'Main', 'MAIN')`); err != nil {
		t.Fatalf("seed workspace row: %v", err)
	}

	createSchemaMigrationsTable(t, tdb)
	// Stamp every unrelated migration so only the new column-add runs.
	stampAllExcept(t, tdb, "20261214_workspace_assignee_restriction", "")

	if err := tdb.Initialize(); err != nil {
		t.Fatalf("run assignee restriction migration: %v", err)
	}

	var defaultsFalse int
	if err := tdb.QueryRow(`
		SELECT COUNT(*) FROM workspaces WHERE id = 1 AND restrict_assignees_to_members = false
	`).Scan(&defaultsFalse); err != nil || defaultsFalse != 1 {
		t.Fatalf("existing workspace with restrict_assignees_to_members=false = %d, %v; want 1", defaultsFalse, err)
	}

	// The switch is writable and round-trips.
	if _, err := tdb.Exec(`UPDATE workspaces SET restrict_assignees_to_members = true WHERE id = 1`); err != nil {
		t.Fatalf("enable assignee restriction: %v", err)
	}
	var enabled bool
	if err := tdb.QueryRow(`SELECT restrict_assignees_to_members FROM workspaces WHERE id = 1`).Scan(&enabled); err != nil || !enabled {
		t.Fatalf("restrict_assignees_to_members = %v, %v; want true", enabled, err)
	}

	// Re-running initialization is idempotent.
	if err := tdb.Initialize(); err != nil {
		t.Fatalf("repeat initialize: %v", err)
	}
	var stamps int
	if err := tdb.QueryRow(`
		SELECT COUNT(*) FROM schema_migrations WHERE version = '20261214_workspace_assignee_restriction'
	`).Scan(&stamps); err != nil || stamps != 1 {
		t.Fatalf("assignee restriction migration stamps = %d, %v; want 1", stamps, err)
	}
}
