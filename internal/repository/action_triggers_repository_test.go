package repository

import (
	"path/filepath"
	"testing"

	"windshift/internal/database"
	"windshift/internal/models"
)

func newActionTriggerTestDB(t *testing.T) database.Database {
	t.Helper()
	db, err := database.NewSQLiteDB(filepath.Join(t.TempDir(), "action-triggers.db"))
	if err != nil {
		t.Fatalf("NewSQLiteDB: %v", err)
	}
	if err := db.Initialize(); err != nil {
		_ = db.Close()
		t.Fatalf("Initialize: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db
}

func insertActionTriggerWorkspace(t *testing.T, db database.Database) int {
	t.Helper()
	var id int
	if err := db.QueryRowWrite(`
		INSERT INTO workspaces (name, key, description, active, is_personal)
		VALUES ('Trigger scope', 'TRG', '', true, false)
		RETURNING id
	`).Scan(&id); err != nil {
		t.Fatalf("insert workspace: %v", err)
	}
	return id
}

func TestActionTriggersRoundTrip(t *testing.T) {
	db := newActionTriggerTestDB(t)
	repo := NewActionRepository(db)
	workspaceID := insertActionTriggerWorkspace(t, db)

	action := &models.Action{
		WorkspaceID: workspaceID,
		Name:        "review linked PR",
		IsEnabled:   true,
		Triggers: []models.ActionTrigger{
			{Position: 0, TriggerType: models.ActionTriggerSCMPRLinked, TriggerConfig: `{}`},
			{Position: 1, TriggerType: models.ActionTriggerSCMPRHeadUpdated, TriggerConfig: `{"repository_full_name":"acme/widgets"}`},
		},
	}
	action.SetPrimaryTrigger()
	id, err := repo.Create(action)
	if err != nil {
		t.Fatalf("Create: %v", err)
	}

	loaded, err := repo.GetByID(id)
	if err != nil {
		t.Fatalf("GetByID: %v", err)
	}
	if len(loaded.Triggers) != 2 {
		t.Fatalf("loaded triggers = %d, want 2", len(loaded.Triggers))
	}
	if loaded.Triggers[0].Position != 0 || loaded.Triggers[0].TriggerType != models.ActionTriggerSCMPRLinked {
		t.Fatalf("trigger[0] = %+v, want scm_pr_linked at position 0", loaded.Triggers[0])
	}
	if loaded.Triggers[1].TriggerType != models.ActionTriggerSCMPRHeadUpdated || loaded.Triggers[1].TriggerConfig != `{"repository_full_name":"acme/widgets"}` {
		t.Fatalf("trigger[1] = %+v, want scm_pr_head_updated with config", loaded.Triggers[1])
	}
	if loaded.TriggerType != models.ActionTriggerSCMPRLinked {
		t.Fatalf("primary trigger type = %q, want mirrored scm_pr_linked", loaded.TriggerType)
	}
}

func TestActionTriggerReplaceOnUpdate(t *testing.T) {
	db := newActionTriggerTestDB(t)
	repo := NewActionRepository(db)
	workspaceID := insertActionTriggerWorkspace(t, db)

	action := &models.Action{
		WorkspaceID: workspaceID,
		Name:        "swap triggers",
		IsEnabled:   true,
		Triggers: []models.ActionTrigger{
			{Position: 0, TriggerType: models.ActionTriggerItemCreated},
			{Position: 1, TriggerType: models.ActionTriggerItemUpdated},
		},
	}
	action.SetPrimaryTrigger()
	id, err := repo.Create(action)
	if err != nil {
		t.Fatalf("Create: %v", err)
	}

	loaded, err := repo.GetByID(id)
	if err != nil {
		t.Fatalf("GetByID: %v", err)
	}
	loaded.Triggers = []models.ActionTrigger{
		{Position: 0, TriggerType: models.ActionTriggerSCMPRMerged, TriggerConfig: `{}`},
	}
	loaded.SetPrimaryTrigger()
	if err := repo.Update(loaded); err != nil {
		t.Fatalf("Update: %v", err)
	}

	reloaded, err := repo.GetByID(id)
	if err != nil {
		t.Fatalf("GetByID after update: %v", err)
	}
	if len(reloaded.Triggers) != 1 || reloaded.Triggers[0].TriggerType != models.ActionTriggerSCMPRMerged {
		t.Fatalf("reloaded triggers = %+v, want a single scm_pr_merged", reloaded.Triggers)
	}
	if reloaded.TriggerType != models.ActionTriggerSCMPRMerged {
		t.Fatalf("primary trigger type = %q, want scm_pr_merged", reloaded.TriggerType)
	}
}

func TestListEnabledByTriggerFindsNonPrimaryTrigger(t *testing.T) {
	db := newActionTriggerTestDB(t)
	repo := NewActionRepository(db)
	workspaceID := insertActionTriggerWorkspace(t, db)

	action := &models.Action{
		WorkspaceID: workspaceID,
		Name:        "multi",
		IsEnabled:   true,
		Triggers: []models.ActionTrigger{
			{Position: 0, TriggerType: models.ActionTriggerItemCreated},
			{Position: 1, TriggerType: models.ActionTriggerSCMPRHeadUpdated},
		},
	}
	action.SetPrimaryTrigger()
	if _, err := repo.Create(action); err != nil {
		t.Fatalf("Create: %v", err)
	}

	actions, err := repo.ListEnabledByTrigger(models.ActionTriggerSCMPRHeadUpdated)
	if err != nil {
		t.Fatalf("ListEnabledByTrigger: %v", err)
	}
	if len(actions) != 1 || actions[0].Name != "multi" {
		t.Fatalf("ListEnabledByTrigger = %+v, want the action via its non-primary trigger", actions)
	}
}
