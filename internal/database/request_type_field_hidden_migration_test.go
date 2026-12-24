//go:build test

package database_test

import (
	"testing"

	"windshift/internal/testutils"
)

// seedLegacyRequestTypeFields creates the pre-migration request_types and
// request_type_fields shapes: no is_hidden column, so the migration under test
// has to add it and backfill a title field. Direct SQL is required because the
// fresh schema already carries the column.
func seedLegacyRequestTypeFields(t *testing.T, tdb *testutils.TestDB) {
	t.Helper()

	idColumn := "INTEGER PRIMARY KEY AUTOINCREMENT"
	createdAt := "DATETIME DEFAULT CURRENT_TIMESTAMP"
	updatedAt := "DATETIME DEFAULT CURRENT_TIMESTAMP"
	if testutils.IsPostgres() {
		idColumn = "SERIAL PRIMARY KEY"
		createdAt = "TIMESTAMPTZ DEFAULT CURRENT_TIMESTAMP"
		updatedAt = "TIMESTAMPTZ DEFAULT CURRENT_TIMESTAMP"
	}

	statements := []string{
		`CREATE TABLE channels (id ` + idColumn + `, type TEXT NOT NULL DEFAULT 'portal', config TEXT)`,
		`CREATE TABLE item_types (id ` + idColumn + `)`,
		`CREATE TABLE request_types (
			id ` + idColumn + `,
			channel_id INTEGER NOT NULL,
			name TEXT NOT NULL,
			description TEXT DEFAULT '',
			item_type_id INTEGER NOT NULL,
			icon TEXT DEFAULT 'FileText',
			color TEXT DEFAULT '#6b7280',
			display_order INTEGER DEFAULT 0,
			is_active BOOLEAN DEFAULT TRUE,
			config TEXT DEFAULT NULL,
			visibility_group_ids TEXT DEFAULT NULL,
			visibility_org_ids TEXT DEFAULT NULL,
			workspace_id INTEGER DEFAULT NULL,
			title_template TEXT NOT NULL DEFAULT '',
			kind TEXT NOT NULL DEFAULT '',
			created_at ` + createdAt + `,
			updated_at ` + updatedAt + `
		)`,
		`CREATE TABLE request_type_fields (
			id ` + idColumn + `,
			request_type_id INTEGER NOT NULL,
			field_identifier TEXT NOT NULL,
			field_type TEXT NOT NULL,
			is_required BOOLEAN DEFAULT false,
			display_order INTEGER DEFAULT 0,
			options TEXT,
			display_name TEXT,
			description TEXT,
			step_number INTEGER DEFAULT 1,
			virtual_field_type TEXT,
			virtual_field_options TEXT,
			created_at ` + createdAt + `,
			updated_at ` + updatedAt + `
		)`,
		`INSERT INTO workspaces (id) VALUES (1)`,
		`INSERT INTO item_types (id) VALUES (1)`,
		`INSERT INTO channels (id, type) VALUES (10, 'form')`,
		`INSERT INTO request_types (id, channel_id, name, item_type_id, workspace_id, title_template, kind) VALUES
			(100, 10, 'Template form', 1, 1, 'Request from {{requester.name}}', ''),
			(101, 10, 'Broken form', 1, 1, '', ''),
			(102, 10, 'Email intake', 1, 1, '', 'email')`,
		`INSERT INTO request_type_fields (request_type_id, field_identifier, field_type, is_required, display_order) VALUES
			(100, 'description', 'default', false, 0)`,
	}
	for _, statement := range statements {
		if _, err := tdb.Exec(statement); err != nil {
			t.Fatalf("seed legacy request type fields with %q: %v", statement, err)
		}
	}
}

// TestRequestTypeFieldHiddenMigration_BackfillsTitleField covers the upgrade
// path: the column is added and every non-email request type that lacks a
// title field gets one. A form that relied on its title template keeps that
// behavior with the seeded field hidden; a form with neither gets a visible
// field so it can produce a title again.
func TestRequestTypeFieldHiddenMigration_BackfillsTitleField(t *testing.T) {
	tdb := testutils.CreateFreshDB(t, false)
	seedCanonicalSchemaCheckpoint(t, tdb)
	seedMinimalWorkspaces(t, tdb)
	seedLegacyRequestTypeFields(t, tdb)

	createSchemaMigrationsTable(t, tdb)
	stampAllExcept(t, tdb, "20261228_request_type_field_hidden", "")

	if err := tdb.Initialize(); err != nil {
		t.Fatalf("run request type field hidden migration: %v", err)
	}

	if n := countFixtureRows(t, tdb, columnPresentQuery("request_type_fields", "is_hidden")); n != 1 {
		t.Fatalf("is_hidden column present = %d, want 1", n)
	}

	if n := countFixtureRows(t, tdb, `SELECT COUNT(*) FROM request_type_fields WHERE request_type_id = 100 AND field_identifier = 'title' AND is_hidden = true`); n != 1 {
		t.Fatalf("template form hidden title rows = %d, want 1", n)
	}
	if n := countFixtureRows(t, tdb, `SELECT COUNT(*) FROM request_type_fields WHERE request_type_id = 101 AND field_identifier = 'title' AND is_hidden = false`); n != 1 {
		t.Fatalf("broken form visible title rows = %d, want 1", n)
	}
	if n := countFixtureRows(t, tdb, `SELECT COUNT(*) FROM request_type_fields WHERE request_type_id = 102`); n != 0 {
		t.Fatalf("email intake field rows = %d, want 0", n)
	}

	// Re-running Initialize must not duplicate the backfilled field.
	if err := tdb.Initialize(); err != nil {
		t.Fatalf("repeat initialize: %v", err)
	}
	if n := countFixtureRows(t, tdb, `SELECT COUNT(*) FROM request_type_fields WHERE request_type_id = 100 AND field_identifier = 'title'`); n != 1 {
		t.Fatalf("title rows after repeat initialize = %d, want 1", n)
	}
}
