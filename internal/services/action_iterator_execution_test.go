//go:build test

package services

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"windshift/internal/models"
	"windshift/internal/repository"
	"windshift/internal/testutils"
)

type iteratorRequestExecutor struct {
	items          []int
	fail           bool
	failFirstOnly  bool
	writeCommitted bool
}

func (e *iteratorRequestExecutor) NodeType() models.ActionNodeType {
	return models.ActionNodeHTTPRequest
}

func (e *iteratorRequestExecutor) Execute(_ *models.ActionNode, ctx *models.ExecutionContext, step *models.StepResult) error {
	e.items = append(e.items, ctx.Item.ID)
	step.Output = map[string]any{"item_id": ctx.Item.ID}
	ctx.ReconciliationRequired = e.writeCommitted
	if e.fail && (!e.failFirstOnly || len(e.items) == 1) {
		return errors.New("upstream request failed")
	}
	return nil
}

func TestActionIteratorExecutionStatus(t *testing.T) {
	for _, tc := range []struct {
		name            string
		depth           int
		fail, committed bool
		empty, mixed    bool
		want            models.ActionExecutionStatus
	}{
		{name: "successful children", depth: 1, want: models.ActionStatusCompleted},
		{name: "no related items", depth: 1, empty: true, want: models.ActionStatusCompleted},
		{name: "failed children", depth: 1, fail: true, want: models.ActionStatusFailed},
		{name: "failure followed by success", depth: 1, fail: true, mixed: true, want: models.ActionStatusFailed},
		{name: "nested failed children", depth: 2, fail: true, want: models.ActionStatusFailed},
		{name: "committed write before child failure", depth: 1, fail: true, committed: true, want: models.ActionStatusReconciliationRequired},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tdb := testutils.CreateTestDB(t, true)
			t.Cleanup(func() { _ = tdb.Close() })
			data := tdb.SeedTestData(t)
			db := tdb.GetDatabase()
			createItem := func(title string, parent *int) int {
				t.Helper()
				id, err := CreateItem(db, ItemCreationParams{WorkspaceID: data.WorkspaceID, Title: title, ParentID: parent, CreatorID: &data.UserID})
				if err != nil {
					t.Fatal(err)
				}
				return int(id)
			}
			root := createItem("iterator root", nil)
			parent := root
			if tc.depth == 2 {
				parent = createItem("nested parent", &root)
			}
			var children []int
			if !tc.empty {
				children = []int{createItem("first child", &parent), createItem("second child", &parent)}
			}
			repo := repository.NewActionRepository(db)
			action := &models.Action{WorkspaceID: data.WorkspaceID, Name: tc.name, IsEnabled: true, TriggerType: models.ActionTriggerManual}
			actionID, err := repo.Create(action)
			if err != nil {
				t.Fatal(err)
			}
			action.ID = actionID
			nodes := []models.ActionNode{{ID: 1, NodeType: models.ActionNodeTrigger, NodeConfig: "{}"}}
			edges := []models.ActionEdge{}
			for i := 0; i < tc.depth; i++ {
				id := i + 2
				nodes = append(nodes, models.ActionNode{ID: id, NodeType: models.ActionNodeRelatedItems, NodeConfig: `{"relation":"direct_children"}`})
				edges = append(edges, models.ActionEdge{SourceNodeID: id - 1, TargetNodeID: id})
			}
			id := tc.depth + 2
			nodes = append(nodes, models.ActionNode{ID: id, NodeType: models.ActionNodeHTTPRequest, NodeConfig: "{}"})
			edges = append(edges, models.ActionEdge{SourceNodeID: id - 1, TargetNodeID: id})
			if err := repo.SaveActionWithNodesAndEdges(action, nodes, edges); err != nil {
				t.Fatal(err)
			}
			action, err = repo.GetByID(actionID)
			if err != nil {
				t.Fatal(err)
			}
			service := NewActionService(db, DefaultActionServiceConfig(), nil)
			t.Cleanup(service.Stop)
			probe := &iteratorRequestExecutor{fail: tc.fail, failFirstOnly: tc.mixed, writeCommitted: tc.committed}
			service.RegisterNodeExecutor(probe)

			err = service.ExecuteActionManually(action, root, data.UserID)
			if tc.fail != errors.Is(err, ErrActionCompletedWithFailedSteps) {
				t.Errorf("execution error = %v, want failed steps: %v", err, tc.fail)
			}
			if tc.committed != errors.Is(err, ErrActionReconciliationRequired) {
				t.Errorf("execution error = %v, want reconciliation: %v", err, tc.committed)
			}
			if !tc.fail && err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(probe.items, children) {
				t.Errorf("executed items = %v, want each child once: %v", probe.items, children)
			}
			logs, err := repo.GetExecutionLogsByActionID(actionID, 10, 0)
			if err != nil || len(logs) != 1 {
				t.Fatalf("logs = %v, error = %v", logs, err)
			}
			if logs[0].Status != tc.want {
				t.Errorf("persisted status = %s, want %s", logs[0].Status, tc.want)
			}
			var steps []models.StepResult
			if err := json.Unmarshal([]byte(logs[0].ExecutionTrace), &steps); err != nil {
				t.Fatal(err)
			}
			for level := 0; level < tc.depth; level++ {
				if len(steps) != 1 {
					t.Fatalf("level %d steps = %+v", level, steps)
				}
				wantStatus := models.ActionStatusCompleted
				if tc.fail {
					wantStatus = models.ActionStatusFailed
				}
				if steps[0].Status != wantStatus {
					t.Errorf("level %d iterator status = %s, want %s", level, steps[0].Status, wantStatus)
				}
				if _, ok := steps[0].Output["items"]; ok {
					t.Error("trace retained raw iterator items")
				}
				wantCount := 1
				if level == tc.depth-1 {
					wantCount = len(children)
				}
				if len(steps[0].Iterations) != wantCount {
					t.Fatalf("iteration count = %d, want %d", len(steps[0].Iterations), wantCount)
				}
				if level == tc.depth-1 {
					for i, iteration := range steps[0].Iterations {
						wantError := ""
						wantStatus := models.ActionStatusCompleted
						if tc.fail && (!tc.mixed || i == 0) {
							wantError = "upstream request failed"
							wantStatus = models.ActionStatusFailed
						}
						if len(iteration.Steps) != 1 || iteration.Steps[0].ErrorMessage != wantError || iteration.Steps[0].Status != wantStatus {
							t.Errorf("child trace = %+v, want status %s and error %q", iteration.Steps, wantStatus, wantError)
						}
					}
					break
				}
				steps = steps[0].Iterations[0].Steps
			}
		})
	}
}

func TestActionContainerCleanupIncludesNestedIterations(t *testing.T) {
	dir := t.TempDir()
	logPath := filepath.Join(dir, "docker-calls")
	if err := os.WriteFile(filepath.Join(dir, "docker"), []byte("#!/bin/sh\nprintf '%s\\n' \"$*\" >> \"$DOCKER_CALLS\"\n"), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir)
	t.Setenv("DOCKER_CALLS", logPath)
	containerStep := func(id string) models.StepResult {
		return models.StepResult{NodeType: models.ActionNodeContainerRun, Output: map[string]any{"container_id": id}}
	}
	service := &ActionService{containerService: &ContainerService{}}
	service.cleanupActionContainers([]models.StepResult{
		containerStep("root"),
		{NodeType: models.ActionNodeRelatedItems, Status: models.ActionStatusFailed, Iterations: []models.IterationResult{
			{Steps: []models.StepResult{containerStep("child"), {NodeType: models.ActionNodeRelatedItems, Iterations: []models.IterationResult{
				{Steps: []models.StepResult{containerStep("grandchild")}},
			}}}},
			{Steps: []models.StepResult{containerStep("sibling")}},
		}},
	})
	calls, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatal(err)
	}
	want := "rm -f root\nrm -f child\nrm -f grandchild\nrm -f sibling\n"
	if string(calls) != want {
		t.Fatalf("docker calls = %q, want %q", calls, want)
	}
}
