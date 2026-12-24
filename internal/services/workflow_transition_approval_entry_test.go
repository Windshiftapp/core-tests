//go:build test

package services

import (
	"context"
	"testing"

	"windshift/internal/models"
	"windshift/internal/repository"
	"windshift/internal/testutils"
)

// TestPerformTransitionOpensApprovalEntryWithoutReload covers WI-2385's
// post-commit hook change: entering an approval-bound status must still open a
// request using the post-transition item and the configuration resolved before
// the transition, without a second item read or workspace resolution.
func TestPerformTransitionOpensApprovalEntryWithoutReload(t *testing.T) {
	env := newApprovalTestEnv(t)
	env.createApprovalSet(approvalSetSpec{
		steps: []approvalStepSpec{userStep(0, "Decision", env.approver1)},
	})
	// Start outside the approval-bound status so the transition enters it.
	if _, err := env.db.Exec(`UPDATE items SET status_id = ? WHERE id = ?`, env.statusOpenID, env.itemID); err != nil {
		t.Fatalf("move item to open: %v", err)
	}

	counting := testutils.CountQueries(env.db)
	workflowService := NewWorkflowService(counting)
	approvalService := NewApprovalService(counting, repository.NewLeaveRepository(counting), workflowService)

	counting.ResetQueries()
	result, err := workflowService.PerformTransition(context.Background(), PerformTransitionRequest{
		ItemID:      env.itemID,
		ToStatusID:  env.statusReviewID,
		ActorUserID: env.requestor,
	}, repository.NewItemRepository(counting), nil, approvalService)
	if err != nil {
		t.Fatalf("perform transition: %v", err)
	}
	if result.NoOp || result.NewStatusID == nil || *result.NewStatusID != env.statusReviewID {
		t.Fatalf("transition result = %+v, want a real move to %d", result, env.statusReviewID)
	}

	pending, err := approvalService.GetPendingForItem(context.Background(), env.itemID)
	if err != nil {
		t.Fatalf("load pending approval: %v", err)
	}
	if pending == nil || pending.Status != models.ApprovalRequestStatusPending {
		t.Fatalf("pending approval = %+v, want a pending request", pending)
	}

	if got := counting.CountQueriesContaining("FROM items WHERE id = ?"); got != 1 {
		t.Fatalf("item base reads = %d, want 1 (the pre-gate load)\nqueries:\n%s", got, queryTexts(counting))
	}
	if got := counting.CountQueriesContaining("LEFT JOIN workspace_configuration_sets wcs"); got != 1 {
		t.Fatalf("configuration resolutions = %d, want 1\nqueries:\n%s", got, queryTexts(counting))
	}
}
