//go:build test

package services

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"windshift/internal/models"
	"windshift/internal/repository"
)

type templateBindingResolver map[int]bool

func (r templateBindingResolver) HasReadyCodingAgent(_ int, bindingID int) bool { return r[bindingID] }

func TestActionTemplateService_ReviewTemplateRequiresAndBindsReadyAgent(t *testing.T) {
	st := newBindingTestStack(t, false)
	repo := repository.NewActionRepository(st.DB)
	service := NewActionTemplateService(st.DB, repo)
	service.SetCodingAgentBindingResolver(templateBindingResolver{12: true})

	if _, err := service.ApplyToWorkspaceWithBinding(context.Background(), "review_linked_pr", 1, st.AdminID, 0, ActionWriteMeta{}); !errors.Is(err, ErrCodingAgentBindingRequired) {
		t.Fatalf("missing binding error = %v, want ErrCodingAgentBindingRequired", err)
	}
	if _, err := service.ApplyToWorkspaceWithBinding(context.Background(), "review_linked_pr", 1, st.AdminID, 99, ActionWriteMeta{}); !errors.Is(err, ErrCodingAgentBindingInvalid) {
		t.Fatalf("invalid binding error = %v, want ErrCodingAgentBindingInvalid", err)
	}

	result, err := service.ApplyToWorkspaceWithBinding(context.Background(), "review_linked_pr", 1, st.AdminID, 12, ActionWriteMeta{})
	if err != nil {
		t.Fatalf("apply: %v", err)
	}
	action, err := repo.GetByID(result.ActionID)
	if err != nil {
		t.Fatal(err)
	}
	if len(action.Triggers) != 2 {
		t.Fatalf("triggers = %d, want scm_pr_linked + scm_pr_head_updated", len(action.Triggers))
	}
	if action.ActorUserID == nil || *action.ActorUserID != st.AdminID {
		t.Fatalf("actor = %v, want configuring user %d for the SCM trigger", action.ActorUserID, st.AdminID)
	}
	var found bool
	for _, node := range action.Nodes {
		if node.NodeType != models.ActionNodeRunCodingAgent {
			continue
		}
		found = true
		var config models.RunCodingAgentNodeConfig
		if err := json.Unmarshal([]byte(node.NodeConfig), &config); err != nil {
			t.Fatal(err)
		}
		if config.BindingID != 12 {
			t.Fatalf("binding_id = %d, want 12", config.BindingID)
		}
	}
	if !found {
		t.Fatal("materialized action has no run_coding_agent node")
	}
}
