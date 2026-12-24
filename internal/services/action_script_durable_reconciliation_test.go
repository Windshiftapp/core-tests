//go:build test

package services

import (
	"context"
	"encoding/json"
	"testing"

	"windshift/internal/database"
	"windshift/internal/models"
	"windshift/internal/repository"
	"windshift/internal/testutils"
)

func setupScriptReconciliationAction(t *testing.T, db database.Database, data testutils.TestDataSet, source string, count int) int {
	t.Helper()
	repo := repository.NewActionRepository(db)
	actionID := createDurableTestAction(t, repo, data.WorkspaceID, "script reconciliation", models.ActionTriggerItemCreated)
	previous, err := repo.CreateNode(&models.ActionNode{ActionID: actionID, NodeType: models.ActionNodeTrigger, NodeConfig: "{}"})
	if err != nil {
		t.Fatal(err)
	}
	config, err := json.Marshal(models.ExecuteScriptNodeConfig{Source: source})
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < count; i++ {
		nodeID, err := repo.CreateNode(&models.ActionNode{ActionID: actionID, NodeType: models.ActionNodeExecuteScript, NodeConfig: string(config)})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := repo.CreateEdge(&models.ActionEdge{ActionID: actionID, SourceNodeID: previous, TargetNodeID: nodeID}); err != nil {
			t.Fatal(err)
		}
		previous = nodeID
	}
	return actionID
}

func TestDurableScriptReconciliationRecovery(t *testing.T) {
	cases := []struct {
		name, source     string
		response         int
		prior            models.ActionExecutionStatus
		crashMarker      bool
		nodes, wantCalls int
		wantStatus       models.ActionExecutionStatus
	}{
		{"committed then throws", `windshift.api.request({method:'POST',path:'/items/1/comments',body:{content:'x'}}); throw new Error('after write');`, 201, "", false, 1, 1, models.ActionStatusReconciliationRequired},
		{"uncertain response", `const r = windshift.api.request({method:'POST',path:'/items/1/comments',body:{content:'x'}}); if (!r.ok) throw new Error('uncertain'); return 1;`, 500, "", false, 1, 1, models.ActionStatusReconciliationRequired},
		{"failed attempt retry", `windshift.api.request({method:'POST',path:'/items/1/comments',body:{content:'x'}}); throw new Error('after write');`, 201, models.ActionStatusFailed, false, 1, 1, models.ActionStatusReconciliationRequired},
		{"two nodes share marker", `windshift.api.request({method:'POST',path:'/items/1/comments',body:{content:'x'}}); return 1;`, 201, "", false, 2, 2, models.ActionStatusCompleted},
		{"crash after marker", `windshift.api.request({method:'POST',path:'/items/1/comments',body:{content:'x'}}); return 1;`, 201, models.ActionStatusRunning, true, 1, 0, models.ActionStatusReconciliationRequired},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			tdb := testutils.CreateTestDB(t, true)
			data := tdb.SeedTestData(t)
			db := tdb.GetDatabase()
			itemID, err := CreateItem(db, ItemCreationParams{WorkspaceID: data.WorkspaceID, Title: tc.name, StatusID: &data.StatusID, CreatorID: &data.UserID})
			if err != nil {
				t.Fatal(err)
			}
			actionID := setupScriptReconciliationAction(t, db, data, tc.source, tc.nodes)
			event := durableCreatedEvent(t, 44, "script-recovery-44", data.WorkspaceID, int(itemID), data.UserID)
			repo := repository.NewActionRepository(db)
			if tc.prior != "" {
				id, err := repo.CreateExecutionLog(&models.ActionExecutionLog{ActionID: actionID, TriggerEvent: string(models.ActionTriggerItemCreated), Status: tc.prior, DurableEventKey: event.Key})
				if err != nil {
					t.Fatal(err)
				}
				if tc.crashMarker {
					if err := repo.MarkExecutionReconciliationRequired(id); err != nil {
						t.Fatal(err)
					}
				}
			}
			service := NewActionService(db, DefaultActionServiceConfig(), nil)
			t.Cleanup(service.Stop)
			tokens := &fakeScriptTokens{token: "crw_durable"}
			dispatcher := &fakeScriptDispatcher{response: ScriptAPIResponse{Status: tc.response, Body: []byte(`{"id":1}`)}}
			service.RegisterNodeExecutor(NewExecuteScriptExecutor(tokens, dispatcher).WithWriteMarker(service))
			service.InvalidateWorkspaceCache(data.WorkspaceID)
			consumer := NewDurableActionConsumer(db, service)
			err = consumer.Handle(context.Background(), event)
			wantError := tc.wantStatus == models.ActionStatusReconciliationRequired && !tc.crashMarker
			if (err != nil) != wantError {
				t.Fatalf("first delivery error = %v, wantError=%v", err, wantError)
			}
			log, err := repo.GetExecutionLogByDurableTarget(event.Key, actionID)
			if err != nil {
				t.Fatal(err)
			}
			if log.Status != tc.wantStatus {
				t.Fatalf("status = %s, want %s", log.Status, tc.wantStatus)
			}
			if len(dispatcher.calls) != tc.wantCalls {
				t.Fatalf("first dispatches = %d, want %d", len(dispatcher.calls), tc.wantCalls)
			}
			minted := len(tokens.mintedFor)
			if err := consumer.Handle(context.Background(), event); err != nil {
				t.Fatalf("redelivery: %v", err)
			}
			if len(dispatcher.calls) != tc.wantCalls || len(tokens.mintedFor) != minted {
				t.Fatalf("redelivery repeated work: calls=%d minted=%d", len(dispatcher.calls), len(tokens.mintedFor))
			}
		})
	}
}
