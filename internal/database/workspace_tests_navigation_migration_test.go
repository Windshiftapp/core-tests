//go:build test

package database_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"windshift/internal/testutils"
)

func TestWorkspaceTestsNavigationMigration(t *testing.T) {
	t.Parallel()
	db := testutils.CreateTestDB(t, true)
	defer db.Close()

	// Restore pre-toggle navigation overrides and a collection in the same workspace.
	for _, query := range []string{
		`DELETE FROM schema_migrations WHERE version = '20261215_workspace_tests_navigation'`,
		`INSERT INTO workspaces (id, name, key) VALUES (101, 'Custom', 'CUST'), (102, 'Inherited', 'INH'), (103, 'Legacy', 'LEG')`,
		`INSERT INTO collections (id, workspace_id, name) VALUES (101, 101, 'Board')`,
		`INSERT INTO board_configurations (id, workspace_id, view_settings) VALUES
			(101, 101, '{"enabled_views":["board","pages"],"completed_limit":25}'),
			(102, 102, '{"enabled_views":null}'),
			(103, 103, '{"enabled_views":["test-sets"]}')`,
		`INSERT INTO board_configurations (id, collection_id, view_settings) VALUES (104, 101, '{"enabled_views":["board"]}')`,
	} {
		_, err := db.Exec(query)
		require.NoError(t, err)
	}
	settings := func(id int) string {
		t.Helper()
		var raw string
		require.NoError(t, db.QueryRow(`SELECT view_settings FROM board_configurations WHERE id = ?`, id).Scan(&raw))
		return raw
	}

	require.NoError(t, db.Initialize())
	require.JSONEq(t, `{"enabled_views":["board","pages","tests"],"completed_limit":25}`, settings(101))
	require.JSONEq(t, `{"enabled_views":null}`, settings(102))
	require.JSONEq(t, `{"enabled_views":["test-sets"]}`, settings(103))
	require.JSONEq(t, `{"enabled_views":["board"]}`, settings(104))

	_, err := db.Exec(`UPDATE board_configurations SET view_settings = '{"enabled_views":["board"]}' WHERE id = 101`)
	require.NoError(t, err)
	require.NoError(t, db.Initialize())
	require.JSONEq(t, `{"enabled_views":["board"]}`, settings(101))
}
