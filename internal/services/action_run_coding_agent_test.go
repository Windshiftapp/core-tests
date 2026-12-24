package services

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"windshift/internal/models"
)

type captureReviewDispatcher struct {
	got    ReviewDispatchRequest
	result ReviewDispatchResult
	err    error
	calls  int
}

func (c *captureReviewDispatcher) DispatchReview(_ context.Context, req ReviewDispatchRequest) (ReviewDispatchResult, error) {
	c.calls++
	c.got = req
	return c.result, c.err
}

func reviewAgentNode(t *testing.T, bindingID int) *models.ActionNode {
	t.Helper()
	config, err := json.Marshal(models.RunCodingAgentNodeConfig{BindingID: bindingID})
	if err != nil {
		t.Fatal(err)
	}
	return &models.ActionNode{ID: 3, NodeType: models.ActionNodeRunCodingAgent, NodeConfig: string(config)}
}

func reviewAgentContext(values map[string]any) *models.ExecutionContext {
	return &models.ExecutionContext{
		Context:          context.Background(),
		Action:           &models.Action{ID: 41},
		Event:            &models.ActionEvent{EventType: models.ActionTriggerSCMPRHeadUpdated, WorkspaceID: 5, ItemID: 9, NewValues: values},
		EffectiveActorID: 7,
		ExecutionLogID:   88,
		Variables:        map[string]any{},
	}
}

func validReviewValues() map[string]any {
	return map[string]any{
		"repo.workspace_repository_id": 4,
		"repo.full_name":               "acme/widget",
		"pr.number":                    17,
		"pr.title":                     "Tighten review flow",
		"pr.url":                       "https://example.test/acme/widget/pulls/17",
		"pr.state":                     "open",
		"pr.is_draft":                  false,
		"pr.head_branch":               "feature/review",
		"pr.base_branch":               "main",
		"pr.head_sha":                  "1111111111111111111111111111111111111111",
		"pr.base_sha":                  "2222222222222222222222222222222222222222",
	}
}

func TestRunCodingAgentNodeQueuesReview(t *testing.T) {
	dispatcher := &captureReviewDispatcher{result: ReviewDispatchResult{ReviewID: 21, RunID: 34}}
	exec := NewRunCodingAgentNodeExecutor(dispatcher)
	step := &models.StepResult{}
	if err := exec.Execute(reviewAgentNode(t, 12), reviewAgentContext(validReviewValues()), step); err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if dispatcher.calls != 1 {
		t.Fatalf("dispatch calls = %d, want 1", dispatcher.calls)
	}
	want := ReviewDispatchRequest{
		WorkspaceID: 5, ActionID: 41, ExecutionLogID: 88, ItemID: 9, BindingID: 12, ActorUserID: 7,
		WorkspaceRepositoryID: 4, RepoSlug: "acme/widget", PRNumber: 17, PRTitle: "Tighten review flow",
		PRURL: "https://example.test/acme/widget/pulls/17", BaseBranch: "main", HeadBranch: "feature/review",
		BaseSHA: "2222222222222222222222222222222222222222", HeadSHA: "1111111111111111111111111111111111111111",
	}
	if dispatcher.got != want {
		t.Fatalf("dispatch request\n got: %+v\nwant: %+v", dispatcher.got, want)
	}
	if step.Output["agent_run_id"] != 34 || step.Output["review_id"] != 21 || step.Output["pr_number"] != 17 {
		t.Fatalf("step output = %+v", step.Output)
	}
}

func TestRunCodingAgentNodeSkipsNonOpenAndDraftPRs(t *testing.T) {
	for name, mutate := range map[string]func(map[string]any){
		"merged": func(v map[string]any) { v["pr.state"] = "merged" },
		"draft":  func(v map[string]any) { v["pr.is_draft"] = true },
	} {
		t.Run(name, func(t *testing.T) {
			dispatcher := &captureReviewDispatcher{}
			values := validReviewValues()
			mutate(values)
			step := &models.StepResult{}
			if err := NewRunCodingAgentNodeExecutor(dispatcher).Execute(reviewAgentNode(t, 12), reviewAgentContext(values), step); err != nil {
				t.Fatalf("Execute: %v", err)
			}
			if dispatcher.calls != 0 {
				t.Fatalf("dispatch calls = %d, want 0", dispatcher.calls)
			}
			if step.Output["skipped"] != true {
				t.Fatalf("step output = %+v, want skipped", step.Output)
			}
		})
	}
}

func TestRunCodingAgentNodeDuplicateIsSkipped(t *testing.T) {
	dispatcher := &captureReviewDispatcher{result: ReviewDispatchResult{ReviewID: 21, Duplicate: true}}
	step := &models.StepResult{}
	if err := NewRunCodingAgentNodeExecutor(dispatcher).Execute(reviewAgentNode(t, 12), reviewAgentContext(validReviewValues()), step); err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if step.Output["skipped"] != true {
		t.Fatalf("step output = %+v, want skipped duplicate", step.Output)
	}
}

func TestRunCodingAgentNodeRequiresBindingAndRevision(t *testing.T) {
	for name, tc := range map[string]struct {
		binding int
		values  map[string]any
	}{
		"missing binding": {binding: 0, values: validReviewValues()},
		"missing head": {binding: 12, values: func() map[string]any {
			v := validReviewValues()
			v["pr.head_sha"] = ""
			return v
		}()},
		"missing base": {binding: 12, values: func() map[string]any {
			v := validReviewValues()
			v["pr.base_sha"] = "short"
			return v
		}()},
	} {
		t.Run(name, func(t *testing.T) {
			dispatcher := &captureReviewDispatcher{}
			err := NewRunCodingAgentNodeExecutor(dispatcher).Execute(reviewAgentNode(t, tc.binding), reviewAgentContext(tc.values), &models.StepResult{})
			if err == nil {
				t.Fatal("Execute error = nil, want failure")
			}
			if dispatcher.calls != 0 {
				t.Fatalf("dispatch calls = %d, want 0", dispatcher.calls)
			}
		})
	}
}

func TestRunCodingAgentNodeSurfacesDispatcherReason(t *testing.T) {
	dispatcher := &captureReviewDispatcher{err: errors.New("binding is paused")}
	err := NewRunCodingAgentNodeExecutor(dispatcher).Execute(reviewAgentNode(t, 12), reviewAgentContext(validReviewValues()), &models.StepResult{})
	if err == nil || !errors.Is(err, dispatcher.err) {
		t.Fatalf("Execute error = %v, want wrapped dispatcher reason", err)
	}
}

func TestRunCodingAgentNodeSkipsIteratorItems(t *testing.T) {
	dispatcher := &captureReviewDispatcher{}
	ctx := reviewAgentContext(validReviewValues())
	ctx.Item = &models.Item{ID: 999, WorkspaceID: 5}
	step := &models.StepResult{}
	if err := NewRunCodingAgentNodeExecutor(dispatcher).Execute(reviewAgentNode(t, 12), ctx, step); err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if dispatcher.calls != 0 {
		t.Fatalf("iterator sibling queued %d reviews, want 0", dispatcher.calls)
	}
	if step.Output["skipped"] != true {
		t.Fatalf("step output = %+v, want skipped", step.Output)
	}
}
