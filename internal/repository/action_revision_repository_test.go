package repository

import (
	"testing"

	"windshift/internal/database"
	"windshift/internal/models"
	"windshift/internal/testutils"
)

// TestActionRevisionsSurviveActionDeletion proves revisions are retained after
// the action row is deleted, so an execution log can still be traced back to
// the definition that ran.
func TestActionRevisionsSurviveActionDeletion(t *testing.T) {
	tdb := testutils.CreateTestDB(t, false)
	db := tdb.Database
	repo := NewActionRepository(db)
	revisions := NewActionRevisionRepository(db)

	var workspaceID int
	if err := db.QueryRowWrite(`
		INSERT INTO workspaces (name, key, description, active, is_personal)
		VALUES ('Revision retention', 'REV', '', true, false) RETURNING id
	`).Scan(&workspaceID); err != nil {
		t.Fatalf("insert workspace: %v", err)
	}

	action := &models.Action{
		WorkspaceID: workspaceID, Name: "Retained action", IsEnabled: true,
		TriggerType: models.ActionTriggerManual, AllowedRoleIDs: []int{},
	}
	actionID, err := repo.Create(action)
	if err != nil {
		t.Fatalf("create action: %v", err)
	}
	action.ID = actionID

	if err := database.WithTx(db, func(tx database.Tx) error {
		revisionID, err := revisions.CreateTx(tx, &models.ActionDefinitionRevision{
			ActionID: actionID, WorkspaceID: workspaceID, RevisionNumber: 1,
			Source:   models.ActionRevisionSourceCreate,
			Snapshot: models.NewActionDefinitionSnapshot(action, nil, nil),
		})
		if err != nil {
			return err
		}
		return repo.SetCurrentRevisionTx(tx, actionID, revisionID)
	}); err != nil {
		t.Fatalf("persist revision: %v", err)
	}

	if err := repo.Delete(actionID); err != nil {
		t.Fatalf("delete action: %v", err)
	}

	var actions int
	if err := db.QueryRow(`SELECT COUNT(*) FROM actions WHERE id = ?`, actionID).Scan(&actions); err != nil {
		t.Fatalf("count actions: %v", err)
	}
	if actions != 0 {
		t.Fatalf("action still present after delete")
	}

	var retained int
	if err := db.QueryRow(`SELECT COUNT(*) FROM action_definition_revisions WHERE action_id = ?`, actionID).Scan(&retained); err != nil {
		t.Fatalf("count revisions: %v", err)
	}
	if retained != 1 {
		t.Fatalf("retained revisions = %d, want 1", retained)
	}
}

// TestActionRevisionNumbersArePerAction proves revision numbering is scoped to
// the action, not global, so two actions can both start at 1.
func TestActionRevisionNumbersArePerAction(t *testing.T) {
	tdb := testutils.CreateTestDB(t, false)
	db := tdb.Database
	repo := NewActionRepository(db)
	revisions := NewActionRevisionRepository(db)

	var workspaceID int
	if err := db.QueryRowWrite(`
		INSERT INTO workspaces (name, key, description, active, is_personal)
		VALUES ('Revision numbering', 'REVN', '', true, false) RETURNING id
	`).Scan(&workspaceID); err != nil {
		t.Fatalf("insert workspace: %v", err)
	}

	for i := 0; i < 2; i++ {
		action := &models.Action{
			WorkspaceID: workspaceID, Name: "Action", IsEnabled: true,
			TriggerType: models.ActionTriggerManual, AllowedRoleIDs: []int{},
		}
		actionID, err := repo.Create(action)
		if err != nil {
			t.Fatalf("create action: %v", err)
		}
		action.ID = actionID
		if err := database.WithTx(db, func(tx database.Tx) error {
			number, err := revisions.NextRevisionNumberTx(tx, actionID)
			if err != nil {
				return err
			}
			if number != 1 {
				t.Fatalf("first revision number = %d, want 1", number)
			}
			if _, err := revisions.CreateTx(tx, &models.ActionDefinitionRevision{
				ActionID: actionID, WorkspaceID: workspaceID, RevisionNumber: number,
				Source:   models.ActionRevisionSourceCreate,
				Snapshot: models.NewActionDefinitionSnapshot(action, nil, nil),
			}); err != nil {
				return err
			}
			next, err := revisions.NextRevisionNumberTx(tx, actionID)
			if err != nil {
				return err
			}
			if next != 2 {
				t.Fatalf("second revision number = %d, want 2", next)
			}
			return nil
		}); err != nil {
			t.Fatalf("persist revisions: %v", err)
		}
	}
}
