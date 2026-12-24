//go:build test

package services

import (
	"errors"
	"testing"

	"windshift/internal/models"
	"windshift/internal/repository"
	"windshift/internal/testutils"
)

func TestPersonalWorkspaceActionGrants(t *testing.T) {
	t.Parallel()
	tdb := testutils.CreateTestDB(t, true)
	t.Cleanup(func() { _ = tdb.Close() })
	data := tdb.SeedTestData(t)
	ws := seedPersonalWorkspaceRow(t, tdb, data.UserID)
	db := tdb.GetDatabase()
	permissions, _ := newPermissionServiceForTest(t, db)
	env := permTestEnv{tb: t, db: db, service: permissions}
	direct := env.insertUser("direct@example.test")
	member := env.insertUser("member@example.test")
	admin := env.insertUser("admin-grant@example.test")
	env.grantUserGlobal(admin, models.PermissionSystemAdmin)
	group := env.insertGroup("Managers", true)
	env.addGroupMember(group, member)
	role := env.roleID("Administrator")
	for _, id := range []int{ws, data.WorkspaceID} {
		env.assignUserWorkspaceRole(direct, id, role)
		env.assignGroupWorkspaceRole(group, id, role)
	}
	for _, userID := range []int{direct, member, admin} {
		grants, err := permissions.HasWorkspacePermissions(userID, ws, []string{models.PermissionActionManage, models.PermissionItemEdit})
		if err != nil || grants[models.PermissionActionManage] || !grants[models.PermissionItemEdit] {
			t.Errorf("user %d personal grants = %v, err = %v", userID, grants, err)
		}
		snapshot, err := permissions.GetUserEffectivePermissions(userID)
		if err != nil || snapshot.WorkspacePermissions[ws][models.PermissionActionManage] {
			t.Errorf("user %d unexpected personal action grant in snapshot, err = %v", userID, err)
		}
		if ok, err := permissions.HasWorkspacePermission(userID, data.WorkspaceID, models.PermissionActionManage); err != nil || !ok {
			t.Errorf("user %d regular management = %v, err = %v", userID, ok, err)
		}
	}
}

func TestPersonalWorkspaceActionsStayDormant(t *testing.T) {
	t.Parallel()
	tdb := testutils.CreateTestDB(t, true)
	t.Cleanup(func() { _ = tdb.Close() })
	data := tdb.SeedTestData(t)
	db := tdb.GetDatabase()
	ws := seedPersonalWorkspaceRow(t, tdb, data.UserID)
	item, err := CreateItem(db, ItemCreationParams{
		WorkspaceID: ws, Title: "Personal task", CreatorID: &data.UserID, IsTask: true, ValidatingUserID: data.UserID,
	})
	if err != nil {
		t.Fatal(err)
	}

	// Simulate definitions persisted before personal workspaces excluded automation.
	repo := repository.NewActionRepository(db)
	manual := createDurableTestAction(t, repo, ws, "manual", models.ActionTriggerManual)
	eventID := createDurableTestAction(t, repo, ws, "created", models.ActionTriggerItemCreated)
	createDurableTestAction(t, repo, ws, "inactive", models.ActionTriggerItemInactive)
	regular := createDurableTestAction(t, repo, data.WorkspaceID, "regular", models.ActionTriggerItemInactive)
	runtime := NewActionService(db, DefaultActionServiceConfig(), nil)
	t.Cleanup(runtime.Stop)
	permissions, _ := newPermissionServiceForTest(t, db)
	app := NewActionApplicationService(db, repo, repository.NewItemRepository(db), permissions, runtime, nil)
	if actions, err := app.ListManualActions(data.UserID, ws); err != nil || len(actions) != 0 {
		t.Errorf("manual actions = %v, err = %v", actions, err)
	}
	if _, err := app.Execute(data.UserID, ws, manual, int(item)); !errors.Is(err, ErrActionNotVisible) {
		t.Errorf("manual execution = %v, want not visible", err)
	}
	legacy, err := repo.GetByID(manual)
	if err != nil {
		t.Fatal(err)
	}
	if err := runtime.ExecuteActionManually(legacy, int(item), data.UserID); !errors.Is(err, ErrActionNotVisible) {
		t.Errorf("direct execution = %v, want not visible", err)
	}
	if _, err := app.Create(data.UserID, ws, AuditActor{UserID: data.UserID}, models.CreateActionRequest{
		Name: "new", TriggerType: models.ActionTriggerManual,
	}); !errors.Is(err, ErrActionNotVisible) {
		t.Errorf("create = %v, want not visible", err)
	}
	if scheduled, err := repo.ListEnabledByTrigger(models.ActionTriggerItemInactive); err != nil || len(scheduled) != 1 || scheduled[0].ID != regular {
		t.Errorf("scheduled = %v, err = %v, want only regular action", scheduled, err)
	}
	runtime.InvalidateWorkspaceCache(ws)
	if actions, err := repo.ListEnabledByWorkspace(ws); err != nil || len(actions) != 0 {
		t.Errorf("personal cache candidates = %v, err = %v", actions, err)
	}
	// A previously cached target must also be inert at dispatch.
	stale, err := repo.GetByID(eventID)
	if err != nil {
		t.Fatal(err)
	}
	runtime.cacheMu.Lock()
	runtime.actionCache[ws] = []*models.Action{stale}
	runtime.cacheMu.Unlock()
	dispatcher := SideEffectDispatcher{actions: runtime}
	if err := dispatcher.runWorkspaceActions(t.Context(), "stale-personal", &models.ActionEvent{
		EventType: models.ActionTriggerItemCreated, WorkspaceID: ws, ItemID: int(item), ActorUserID: data.UserID,
	}); err != nil {
		t.Errorf("stale target should be skipped without retry: %v", err)
	}
	consumer := NewDurableActionConsumer(db, runtime)
	event := durableCreatedEvent(t, 41, "old-personal", ws, int(item), data.UserID)
	if err := consumer.targets.Materialize(t.Context(), event, DurableItemActionConsumerKey, string(models.ActionTriggerItemCreated), []int{eventID}); err != nil {
		t.Fatal(err)
	}
	if err := consumer.Handle(t.Context(), event); err != nil {
		t.Errorf("frozen target should be skipped without retry: %v", err)
	}
	var state string
	if err := db.QueryRow(`SELECT state FROM action_event_targets WHERE event_key = ? AND action_id = ?`, event.Key, eventID).Scan(&state); err != nil || state != "skipped" {
		t.Errorf("target state = %q, err = %v", state, err)
	}
	if err := consumer.Handle(t.Context(), durableCreatedEvent(t, 42, "new-personal", ws, int(item), data.UserID)); err != nil {
		t.Fatal(err)
	}
	var count int
	if err := db.QueryRow(`SELECT COUNT(*) FROM actions WHERE workspace_id = ? AND is_enabled = true`, ws).Scan(&count); err != nil || count != 3 {
		t.Errorf("retained actions = %d, err = %v, want original three", count, err)
	}
	if logs, err := repo.GetExecutionLogsByWorkspaceID(ws, 10, 0); err != nil || len(logs) != 0 {
		t.Errorf("personal execution logs = %v, err = %v", logs, err)
	}
}
