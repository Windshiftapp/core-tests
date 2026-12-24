//go:build test

package actionutil

import (
	"context"
	"errors"
	"testing"

	"windshift/internal/models"
)

func TestRunFlowCancellationPreventsNextDispatch(t *testing.T) {
	for _, cancelBeforeStart := range []bool{true, false} {
		name := "between steps"
		if cancelBeforeStart {
			name = "before first step"
		}
		t.Run(name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			if cancelBeforeStart {
				cancel()
			}
			calls := 0
			run, err := RunFlow(ctx, []models.ActionNode{
				{ID: 1, NodeType: models.ActionNodeHTTPRequest},
				{ID: 2, NodeType: models.ActionNodeHTTPRequest},
			}, []models.ActionEdge{{SourceNodeID: 1, TargetNodeID: 2}}, FlowOptions{
				AllowRoots: true,
				OnStep:     func(_ *models.StepResult) { cancel() },
			}, func(_ *models.ActionNode, _ *models.StepResult, _ func(int)) error { calls++; return nil })
			if !errors.Is(err, context.Canceled) {
				t.Fatalf("error = %v, want context.Canceled", err)
			}
			wantCalls := 1
			if cancelBeforeStart {
				wantCalls = 0
			}
			if calls != wantCalls {
				t.Errorf("dispatched %d requests, want %d", calls, wantCalls)
			}
			if len(run.Steps) != wantCalls {
				t.Fatalf("recorded %d steps, want %d", len(run.Steps), wantCalls)
			}
			if wantCalls == 1 && run.Steps[0].Status != models.ActionStatusCompleted {
				t.Errorf("completed step status = %s", run.Steps[0].Status)
			}
		})
	}
}
