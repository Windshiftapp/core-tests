//go:build test

package services

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"sync"
	"testing"

	"windshift/internal/logger"
	"windshift/internal/models"
	"windshift/internal/repository"
	"windshift/internal/testutils"
)

func TestActionRevisionMutationRollsBackOnPersistenceFailure(t *testing.T) {
	for _, table := range []string{"action_definition_revisions", "audit_logs"} {
		for _, operation := range []string{"create", "update"} {
			t.Run(table+"/"+operation, func(t *testing.T) {
				tdb := testutils.CreateTestDB(t, true)
				data := tdb.SeedTestData(t)
				db := tdb.GetDatabase()
				repo := repository.NewActionRepository(db)
				service := NewActionDefinitionService(db, repo, nil)
				action := &models.Action{WorkspaceID: data.WorkspaceID, Name: "Original", IsEnabled: true, TriggerType: models.ActionTriggerManual, TriggerConfig: "{}", AllowedRoleIDs: []int{}}
				nodes := []models.ActionNode{{ID: -1, NodeType: models.ActionNodeTrigger, NodeConfig: "{}"}}
				meta := ActionWriteMeta{Actor: AuditActor{UserID: data.UserID}, PrimaryActionType: logger.ActionAutomationCreate}
				if operation == "update" {
					created, validation, err := service.Create(action, nodes, nil, meta)
					if err != nil || len(validation) > 0 {
						t.Fatalf("setup: %v %v", err, validation)
					}
					action = created
					meta.PrimaryActionType = logger.ActionAutomationUpdate
				}
				counts := map[string]int{}
				for _, name := range []string{"actions", "action_nodes", "action_edges", "action_definition_revisions", "audit_logs"} {
					var count int
					if err := db.QueryRow("SELECT COUNT(*) FROM " + name).Scan(&count); err != nil {
						t.Fatal(err)
					}
					counts[name] = count
				}
				// Failure injection preserves the production schema and exercises the real transaction.
				if testutils.IsPostgres() {
					if _, err := db.Exec(`CREATE FUNCTION reject_revision_write() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'injected revision persistence failure'; END $$`); err != nil {
						t.Fatal(err)
					}
					if _, err := db.Exec(fmt.Sprintf(`CREATE TRIGGER reject_revision_write BEFORE INSERT ON %s FOR EACH ROW EXECUTE FUNCTION reject_revision_write()`, table)); err != nil {
						t.Fatal(err)
					}
				} else {
					if _, err := db.Exec(fmt.Sprintf(`CREATE TRIGGER reject_revision_write BEFORE INSERT ON %s BEGIN SELECT RAISE(ABORT, 'injected revision persistence failure'); END`, table)); err != nil {
						t.Fatal(err)
					}
				}
				var err error
				if operation == "create" {
					_, _, err = service.Create(action, nodes, nil, meta)
				} else {
					action.Name = "Must roll back"
					_, _, err = service.Save(action, nodes, nil, true, true, models.ActionActorUpdate{}, meta)
				}
				if err == nil || !strings.Contains(err.Error(), "injected revision persistence failure") {
					t.Fatalf("expected injected failure, got %v", err)
				}
				for name, want := range counts {
					var count int
					if err := db.QueryRow("SELECT COUNT(*) FROM " + name).Scan(&count); err != nil {
						t.Fatal(err)
					}
					if count != want {
						t.Errorf("%s count = %d, want %d", name, count, want)
					}
				}
				if operation == "update" {
					stored, err := repo.GetByID(action.ID)
					if err != nil {
						t.Fatal(err)
					}
					if stored.Name != "Original" {
						t.Fatalf("mutation committed despite failure: %q", stored.Name)
					}
				}
			})
		}
	}
}

func TestActionRevisionConcurrentEditsSerializeNumbers(t *testing.T) {
	tdb := testutils.CreateTestDB(t, true)
	data := tdb.SeedTestData(t)
	db := tdb.GetDatabase()
	repo := repository.NewActionRepository(db)
	service := NewActionDefinitionService(db, repo, nil)
	action, validation, err := service.Create(&models.Action{WorkspaceID: data.WorkspaceID, Name: "Concurrent", IsEnabled: true, TriggerType: models.ActionTriggerManual, TriggerConfig: "{}", AllowedRoleIDs: []int{}}, []models.ActionNode{{ID: -1, NodeType: models.ActionNodeTrigger, NodeConfig: "{}"}}, nil, ActionWriteMeta{})
	if err != nil || len(validation) > 0 {
		t.Fatalf("create: %v %v", err, validation)
	}
	start := make(chan struct{})
	errors := make(chan error, 2)
	var wg sync.WaitGroup
	for i := 0; i < 2; i++ {
		copy := *action
		copy.Name = fmt.Sprintf("Edit %d", i)
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			_, _, err := service.Save(&copy, nil, nil, false, false, models.ActionActorUpdate{}, ActionWriteMeta{})
			errors <- err
		}()
	}
	close(start)
	wg.Wait()
	close(errors)
	for err := range errors {
		if err != nil {
			t.Fatal(err)
		}
	}
	revisions := repository.NewActionRevisionRepository(db)
	list, total, err := revisions.ListSummariesByAction(action.ID, data.WorkspaceID, 10, 0)
	if err != nil {
		t.Fatal(err)
	}
	if total != 3 || len(list) != 3 {
		t.Fatalf("revisions: %v total=%d", list, total)
	}
	for i, revision := range list {
		if revision.RevisionNumber != 3-i {
			t.Fatalf("non-serial revisions: %v", list)
		}
	}
}

func TestActionRevisionDurableRetryRunsFrozenDefinition(t *testing.T) {
	tdb := testutils.CreateTestDB(t, true)
	data := tdb.SeedTestData(t)
	db := tdb.GetDatabase()
	repo := repository.NewActionRepository(db)
	definitions := NewActionDefinitionService(db, repo, nil)
	nodes := []models.ActionNode{{ID: -1, NodeType: models.ActionNodeTrigger, NodeConfig: "{}"}, {ID: -2, NodeType: models.ActionNodeExecuteScript, NodeConfig: scriptConfig(t, models.ExecuteScriptNodeConfig{Source: `return windshift.api.request({method:'GET',path:'/items/11'}).status;`})}}
	edges := []models.ActionEdge{{SourceNodeID: -1, TargetNodeID: -2, EdgeType: "default"}}
	action, validation, err := definitions.Create(&models.Action{WorkspaceID: data.WorkspaceID, Name: "Frozen", IsEnabled: true, TriggerType: models.ActionTriggerManual, TriggerConfig: "{}", AllowedRoleIDs: []int{}}, nodes, edges, ActionWriteMeta{})
	if err != nil || len(validation) > 0 {
		t.Fatalf("create: %v %v", err, validation)
	}
	firstRevision := *action.CurrentRevisionID
	if _, err := repo.CreateExecutionLog(&models.ActionExecutionLog{ActionID: action.ID, TriggerEvent: string(models.ActionTriggerManual), Status: models.ActionStatusFailed, DurableEventKey: "frozen-retry", DefinitionRevisionID: &firstRevision}); err != nil {
		t.Fatal(err)
	}
	nodes[1].NodeConfig = scriptConfig(t, models.ExecuteScriptNodeConfig{Source: `return windshift.api.request({method:'GET',path:'/items/22'}).status;`})
	updated, validation, err := definitions.Save(action, nodes, edges, true, true, models.ActionActorUpdate{}, ActionWriteMeta{})
	if err != nil || len(validation) > 0 {
		t.Fatalf("update: %v %v", err, validation)
	}
	service := NewActionService(db, DefaultActionServiceConfig(), nil)
	t.Cleanup(service.Stop)
	dispatcher := &fakeScriptDispatcher{response: ScriptAPIResponse{Status: 200, Body: []byte(`{}`)}}
	service.RegisterNodeExecutor(NewExecuteScriptExecutor(&fakeScriptTokens{}, dispatcher))
	if err := service.executeActionForEvent(context.Background(), updated, &models.ActionEvent{EventType: models.ActionTriggerManual, ActorUserID: data.UserID, WorkspaceID: data.WorkspaceID}, nil, "frozen-retry"); err != nil {
		t.Fatal(err)
	}
	if len(dispatcher.calls) != 1 || dispatcher.calls[0].Path != "/items/11" {
		t.Fatalf("retry ran changed definition: %v", dispatcher.calls)
	}
	log, err := repo.GetExecutionLogByDurableTarget("frozen-retry", action.ID)
	if err != nil {
		t.Fatal(err)
	}
	if log.DefinitionRevisionID == nil || *log.DefinitionRevisionID != firstRevision {
		t.Fatalf("lost original binding: %#v", log.DefinitionRevisionID)
	}
	if *updated.CurrentRevisionID == firstRevision || !strings.Contains(updated.Nodes[1].NodeConfig, "/items/22") {
		t.Fatal("runtime mutated the cached current definition")
	}
}

func TestActionRevisionExecutionRecordsBoundActor(t *testing.T) {
	tdb := testutils.CreateTestDB(t, true)
	data := tdb.SeedTestData(t)
	db := tdb.GetDatabase()
	repo := repository.NewActionRepository(db)
	definitions := NewActionDefinitionService(db, repo, nil)
	nodes := []models.ActionNode{{ID: -1, NodeType: models.ActionNodeTrigger, NodeConfig: "{}"}, {ID: -2, NodeType: models.ActionNodeExecuteScript, NodeConfig: scriptConfig(t, models.ExecuteScriptNodeConfig{Source: `return actor_user_id;`})}}
	edges := []models.ActionEdge{{SourceNodeID: -1, TargetNodeID: -2, EdgeType: "default"}}
	action, validation, err := definitions.Create(&models.Action{WorkspaceID: data.WorkspaceID, Name: "Actor-bound", IsEnabled: true, ActorUserID: &data.UserID, TriggerType: models.ActionTriggerManual, TriggerConfig: "{}", AllowedRoleIDs: []int{}}, nodes, edges, ActionWriteMeta{})
	if err != nil || len(validation) > 0 {
		t.Fatalf("create: %v %v", err, validation)
	}
	service := NewActionService(db, DefaultActionServiceConfig(), nil)
	t.Cleanup(service.Stop)
	service.RegisterNodeExecutor(NewExecuteScriptExecutor(&fakeScriptTokens{}, &fakeScriptDispatcher{}))
	if err := service.executeActionForEvent(context.Background(), action, &models.ActionEvent{EventType: models.ActionTriggerManual, WorkspaceID: data.WorkspaceID}, nil, "actor-bound"); err != nil {
		t.Fatal(err)
	}
	var actor sql.NullInt64
	if err := db.QueryRow(`SELECT effective_actor_user_id FROM action_execution_logs WHERE action_id = ?`, action.ID).Scan(&actor); err != nil {
		t.Fatal(err)
	}
	if !actor.Valid || int(actor.Int64) != data.UserID {
		t.Fatalf("recorded actor = %v, want bound actor %d", actor, data.UserID)
	}
}
