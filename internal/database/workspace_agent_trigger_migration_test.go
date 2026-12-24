//go:build test

package database_test

import (
	"testing"

	"windshift/internal/repository"
	"windshift/internal/testutils"
)

func TestWorkspaceAgentPRTriggerMigration(t *testing.T) {
	t.Parallel()
	db := testutils.CreateTestDB(t, true)
	defer db.Close()
	// Simulate an existing workspace before the PR command column was added.
	for _, statement := range []string{
		`ALTER TABLE workspaces DROP COLUMN agent_pr_trigger_token`,
		`DELETE FROM schema_migrations WHERE version='20261213_workspace_agent_pr_trigger'`,
		`INSERT INTO workspaces(id,name,key) VALUES (1,'Existing','EX')`,
	} {
		if _, err := db.Exec(statement); err != nil {
			t.Fatal(err)
		}
	}
	repo := repository.NewWorkspaceRepository(db.GetDatabase())
	checkAfterInit := func(want string) {
		t.Helper()
		if err := db.Initialize(); err != nil {
			t.Fatal(err)
		}
		if got, err := repo.AgentPRTriggerToken(t.Context(), 1); err != nil || got != want {
			t.Fatalf("command after initialization = %q, %v, want %q", got, err, want)
		}
	}
	checkAfterInit("/agent")
	if _, err := db.Exec(`UPDATE workspaces SET agent_pr_trigger_token='/custom' WHERE id=1`); err != nil {
		t.Fatal(err)
	}
	checkAfterInit("/custom")
}
