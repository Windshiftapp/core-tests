//go:build test

package database_test

import (
	"database/sql"
	"encoding/json"
	"testing"

	"windshift/internal/testutils"
)

// TestMigration_ActionDefinitionRevisions_BackfillsBaseline proves the upgrade
// writes a clearly marked baseline revision for a pre-existing action without
// inventing authorship, and points the action at it.
func TestMigration_ActionDefinitionRevisions_BackfillsBaseline(t *testing.T) {
	tdb := testutils.CreateFreshDB(t, false)
	seedCanonicalSchemaCheckpoint(t, tdb)
	seedMinimalWorkspaces(t, tdb)

	idColumn := "INTEGER PRIMARY KEY AUTOINCREMENT"
	timestampType := "DATETIME"
	if testutils.IsPostgres() {
		idColumn = "SERIAL PRIMARY KEY"
		timestampType = "TIMESTAMPTZ"
	}
	for _, statement := range []string{
		`CREATE TABLE actions (
			id ` + idColumn + `,
			workspace_id INTEGER NOT NULL,
			name TEXT NOT NULL,
			description TEXT,
			is_enabled BOOLEAN DEFAULT true,
			trigger_type TEXT NOT NULL,
			trigger_config TEXT,
			created_by INTEGER,
			actor_user_id INTEGER
		)`,
		`CREATE TABLE action_nodes (
			id ` + idColumn + `,
			action_id INTEGER NOT NULL,
			node_type TEXT NOT NULL,
			node_config TEXT NOT NULL,
			position_x REAL DEFAULT 0,
			position_y REAL DEFAULT 0
		)`,
		`CREATE TABLE action_edges (
			id ` + idColumn + `,
			action_id INTEGER NOT NULL,
			source_node_id INTEGER NOT NULL,
			target_node_id INTEGER NOT NULL,
			edge_type TEXT DEFAULT 'default',
			source_handle TEXT,
			target_handle TEXT
		)`,
		`CREATE TABLE action_allowed_roles (
			action_id INTEGER NOT NULL,
			role_id INTEGER NOT NULL,
			PRIMARY KEY (action_id, role_id)
		)`,
		`CREATE TABLE action_execution_logs (
			id ` + idColumn + `,
			action_id INTEGER NOT NULL,
			item_id INTEGER,
			trigger_event TEXT NOT NULL,
			status TEXT NOT NULL,
			started_at ` + timestampType + ` DEFAULT CURRENT_TIMESTAMP
		)`,
	} {
		if _, err := tdb.Exec(statement); err != nil {
			t.Fatalf("seed legacy action schema: %v", err)
		}
	}

	var actionID int
	if _, err := tdb.Exec(`INSERT INTO workspaces (id) VALUES (1)`); err != nil {
		t.Fatalf("seed legacy workspace: %v", err)
	}
	if err := tdb.QueryRowWrite(`
		INSERT INTO actions (workspace_id, name, description, is_enabled, trigger_type, trigger_config, actor_user_id)
		VALUES (1, 'Legacy action', 'legacy description', true, 'manual', '{}', NULL)
		RETURNING id
	`).Scan(&actionID); err != nil {
		t.Fatalf("seed legacy action: %v", err)
	}
	if _, err := tdb.Exec(`
		INSERT INTO action_nodes (action_id, node_type, node_config, position_x, position_y)
		VALUES (?, 'set_field', '{"field_name":"description","value":"legacy"}', 10, 20)
	`, actionID); err != nil {
		t.Fatalf("seed legacy action node: %v", err)
	}

	createSchemaMigrationsTable(t, tdb)
	stampAllExcept(t, tdb, "20261123_action_definition_revisions", "")

	if err := tdb.Initialize(); err != nil {
		t.Fatalf("run action definition revision migration: %v", err)
	}

	var revisionID sql.NullInt64
	if err := tdb.QueryRow(`SELECT current_revision_id FROM actions WHERE id = ?`, actionID).Scan(&revisionID); err != nil {
		t.Fatalf("read current_revision_id: %v", err)
	}
	if !revisionID.Valid {
		t.Fatal("baseline revision was not bound to the action")
	}

	var source, editorSource string
	var editorUserID sql.NullInt64
	var snapshotJSON string
	if err := tdb.QueryRow(`
		SELECT source, editor_user_id, editor_source, snapshot
		FROM action_definition_revisions WHERE id = ?
	`, revisionID.Int64).Scan(&source, &editorUserID, &editorSource, &snapshotJSON); err != nil {
		t.Fatalf("read baseline revision: %v", err)
	}
	if source != "baseline" {
		t.Errorf("source = %q, want baseline", source)
	}
	if editorUserID.Valid {
		t.Errorf("baseline editor_user_id = %d, want NULL (no invented authorship)", editorUserID.Int64)
	}
	if editorSource != "system" {
		t.Errorf("editor_source = %q, want system", editorSource)
	}

	var snapshot struct {
		Name  string `json:"name"`
		Nodes []struct {
			NodeConfig string `json:"node_config"`
		} `json:"nodes"`
	}
	if err := json.Unmarshal([]byte(snapshotJSON), &snapshot); err != nil {
		t.Fatalf("decode baseline snapshot: %v", err)
	}
	if snapshot.Name != "Legacy action" {
		t.Errorf("snapshot name = %q", snapshot.Name)
	}
	if len(snapshot.Nodes) != 1 || snapshot.Nodes[0].NodeConfig == "" {
		t.Errorf("snapshot nodes = %#v, want the persisted node config", snapshot.Nodes)
	}

	// Re-running initialize must not create a second baseline.
	if err := tdb.Initialize(); err != nil {
		t.Fatalf("repeat initialize: %v", err)
	}
	var revisions int
	if err := tdb.QueryRow(`SELECT COUNT(*) FROM action_definition_revisions WHERE action_id = ?`, actionID).Scan(&revisions); err != nil {
		t.Fatalf("count revisions: %v", err)
	}
	if revisions != 1 {
		t.Fatalf("revision count after repeat initialize = %d, want 1", revisions)
	}
}
