package services

import (
	"database/sql"
	"testing"

	"windshift/internal/models"
	"windshift/internal/repository"
	"windshift/internal/testutils"
)

// TestActionDefinitionSaveUsesLockedActor proves a save snapshots the actor
// from the locked action row, not the caller's stale in-memory copy. A rename
// that started before a concurrent actor clear must not republish the cleared
// privileged identity.
func TestActionDefinitionSaveUsesLockedActor(t *testing.T) {
	tdb := testutils.CreateTestDB(t, false)
	repo := repository.NewActionRepository(tdb)
	service := NewActionDefinitionService(tdb, repo, nil)

	var workspaceID int
	if err := tdb.QueryRowWrite(`
		INSERT INTO workspaces (name, key, description, active, is_personal)
		VALUES ('Actor race', 'ARC', '', true, false) RETURNING id
	`).Scan(&workspaceID); err != nil {
		t.Fatalf("insert workspace: %v", err)
	}
	var actorID int
	if err := tdb.QueryRowWrite(`
		INSERT INTO users (email, username, first_name, last_name)
		VALUES ('actor-race@test.com', 'actor_race', 'Actor', 'Race') RETURNING id
	`).Scan(&actorID); err != nil {
		t.Fatalf("insert actor user: %v", err)
	}

	action := &models.Action{
		WorkspaceID: workspaceID, Name: "Privileged", IsEnabled: true,
		TriggerType: models.ActionTriggerManual, ActorUserID: &actorID, AllowedRoleIDs: []int{},
	}
	actionID, err := repo.Create(action)
	if err != nil {
		t.Fatalf("create action: %v", err)
	}
	stale, err := repo.GetByID(actionID)
	if err != nil {
		t.Fatalf("read stale action: %v", err)
	}

	// Concurrent actor clear after the stale read.
	if err := repo.SetActor(actionID, nil); err != nil {
		t.Fatalf("clear actor: %v", err)
	}

	updated, validation, err := service.Save(stale, stale.Nodes, stale.Edges, false, false, models.ActionActorUpdate{}, ActionWriteMeta{})
	if len(validation) > 0 {
		t.Fatalf("unexpected validation errors: %v", validation)
	}
	if err != nil {
		t.Fatalf("save stale action: %v", err)
	}
	if updated.ActorUserID != nil {
		t.Fatalf("returned actor = %d, want nil after concurrent clear", *updated.ActorUserID)
	}

	latest, err := repository.NewActionRevisionRepository(tdb).LatestByAction(actionID)
	if err != nil {
		t.Fatalf("load latest revision: %v", err)
	}
	if latest.Snapshot.ActorUserID != nil {
		t.Fatalf("revision snapshot actor = %d, want nil after concurrent clear", *latest.Snapshot.ActorUserID)
	}

	var actorUserID sql.NullInt64
	if err := tdb.QueryRow(`SELECT actor_user_id FROM actions WHERE id = ?`, actionID).Scan(&actorUserID); err != nil {
		t.Fatalf("read stored actor: %v", err)
	}
	if actorUserID.Valid {
		t.Fatalf("stored actor = %d, want NULL", actorUserID.Int64)
	}
}
