//go:build test

package database_test

import (
	"testing"

	"windshift/internal/testutils"
)

// TestMigration_GeneralChatDrafts_AddsDraftAndAllowsArchivedReplacement starts
// from the pre-migration agent_sessions shape: no draft column and an
// unconditional General-session uniqueness index.
func TestMigration_GeneralChatDrafts_AddsDraftAndAllowsArchivedReplacement(t *testing.T) {
	tdb := testutils.CreateFreshDB(t, false)
	seedCanonicalSchemaCheckpoint(t, tdb)
	seedMinimalWorkspaces(t, tdb)

	idColumn := "INTEGER PRIMARY KEY AUTOINCREMENT"
	if testutils.IsPostgres() {
		idColumn = "SERIAL PRIMARY KEY"
	}
	if _, err := tdb.Exec(`CREATE TABLE agent_sessions (
		id ` + idColumn + `,
		session_type TEXT NOT NULL,
		owner_user_id INTEGER NOT NULL,
		workspace_id INTEGER,
		agent_profile_id INTEGER,
		title TEXT NOT NULL DEFAULT '',
		archived_at TIMESTAMP,
		created_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
		updated_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP
	)`); err != nil {
		t.Fatalf("seed legacy agent_sessions: %v", err)
	}
	if _, err := tdb.Exec(`
		CREATE UNIQUE INDEX idx_agent_sessions_general_owner
			ON agent_sessions(owner_user_id) WHERE session_type = 'general'
	`); err != nil {
		t.Fatalf("seed legacy General index: %v", err)
	}

	createSchemaMigrationsTable(t, tdb)
	stampAllExcept(t, tdb, "20261230_general_chat_drafts", "")

	if err := tdb.Initialize(); err != nil {
		t.Fatalf("run General chat drafts migration: %v", err)
	}
	if n := countFixtureRows(t, tdb, columnPresentQuery("agent_sessions", "draft_text")); n != 1 {
		t.Fatalf("draft_text column absent after migration (count=%d)", n)
	}

	if _, err := tdb.Exec(`
		INSERT INTO agent_sessions(session_type, owner_user_id, title, archived_at)
		VALUES ('general', 10, 'Replaced', CURRENT_TIMESTAMP)
	`); err != nil {
		t.Fatalf("seed archived General session: %v", err)
	}
	if _, err := tdb.Exec(`
		INSERT INTO agent_sessions(session_type, owner_user_id, title, draft_text)
		VALUES ('general', 10, 'Active', 'unsent draft')
	`); err != nil {
		t.Fatalf("archived General session must not block its replacement: %v", err)
	}
	if _, err := tdb.Exec(`
		INSERT INTO agent_sessions(session_type, owner_user_id, title)
		VALUES ('general', 10, 'Second active')
	`); err == nil {
		t.Fatal("expected one active General session per owner")
	}

	if err := tdb.Initialize(); err != nil {
		t.Fatalf("repeat initialize: %v", err)
	}
	var stamps int
	if err := tdb.QueryRow(`
		SELECT COUNT(*) FROM schema_migrations WHERE version = '20261230_general_chat_drafts'
	`).Scan(&stamps); err != nil || stamps != 1 {
		t.Fatalf("General chat drafts migration stamps = %d, %v; want 1", stamps, err)
	}
}
