//go:build test

package repository_test

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"windshift/internal/agentskills"
	"windshift/internal/repository"
	"windshift/internal/testutils"
)

func TestBindingSkillSnapshotQueryBoundsLegacyAttachments(t *testing.T) {
	tdb := testutils.CreateTestDB(t, true)
	t.Cleanup(func() { _ = tdb.Close() })
	db := tdb.GetDatabase()
	ws := testutils.InsertID(t, db, "INSERT INTO workspaces (name, key) VALUES (?, ?)", "Legacy skills", "LS")
	binding := testutils.InsertID(t, db, "INSERT INTO workspace_agent_bindings (workspace_id, acting_user_id, acting_user_kind, created_by_user_id) VALUES (?, 1, 'agent', 1)", ws)
	for i := 0; i < 35; i++ {
		skill := testutils.InsertID(t, db, "INSERT INTO workspace_agent_skills (workspace_id, name, description, body, enabled) VALUES (?, ?, '', 'body', true)", ws, fmt.Sprintf("skill-%02d", i))
		if _, err := db.Exec("INSERT INTO workspace_agent_binding_skills (binding_id, skill_id) VALUES (?, ?)", binding, skill); err != nil {
			t.Fatal(err)
		}
	}
	repo := repository.NewWorkspaceAgentSkillRepository(db)
	rows, err := repo.ListEnabledForBindingSnapshot(context.Background(), binding)
	if err != nil || len(rows) != 33 || rows[32].Name != "skill-32" {
		t.Fatalf("bounded query rows=%d error=%v", len(rows), err)
	}
	grants, err := agentskills.SnapshotBinding(context.Background(), repo, binding, ws)
	if !errors.Is(err, agentskills.ErrSnapshotTooLarge) || grants != nil {
		t.Fatalf("legacy overflow grants=%v error=%v", grants, err)
	}
	ids, err := repo.SkillIDsForBinding(context.Background(), binding)
	if err != nil {
		t.Fatal(err)
	}
	if err := repo.ReplaceBindingSkills(context.Background(), binding, ws, ids); !errors.Is(err, agentskills.ErrSnapshotTooLarge) {
		t.Fatalf("attachment error=%v", err)
	}
	after, err := repo.SkillIDsForBinding(context.Background(), binding)
	if err != nil || len(after) != 35 {
		t.Fatalf("rejected replacement changed attachments: ids=%v error=%v", after, err)
	}
}
