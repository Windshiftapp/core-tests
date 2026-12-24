//go:build test

package services

import (
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"windshift/internal/database"
	"windshift/internal/models"
	"windshift/internal/repository"
	"windshift/internal/testutils"
)

func approvalRuntime(t *testing.T) *approvalTestEnv {
	t.Helper()
	db := testutils.CreateTestDB(t, false)
	t.Cleanup(func() { _ = db.Close() })
	return approvalEnvWithDB(t, db.GetDatabase())
}

func (e *approvalTestEnv) pendingReview(t *testing.T, steps ...approvalStepSpec) *models.ApprovalRequest {
	t.Helper()
	e.createApprovalSet(approvalSetSpec{steps: steps})
	req, err := e.approvalService.RequestApproval(t.Context(), e.itemID, e.statusReviewID, e.statusOpenID, e.requestor)
	if err != nil || req == nil || req.Status != "pending" {
		t.Fatalf("open review: %+v, %v", req, err)
	}
	return req
}

func TestApprovalConcurrentOutcomes(t *testing.T) {
	t.Parallel()
	for _, other := range []string{"reject", "cancel", "escalate", "quorum"} {
		t.Run(other, func(t *testing.T) {
			e := approvalRuntime(t)
			role := e.insertApprovalRole(e.approver1, e.approver2)
			step := approvalStepSpec{name: "Review", source: "role", roleID: &role, escalateAction: "auto_reject"}
			if other == "quorum" {
				step.quorumMode = "all"
			}
			req := e.pendingReview(t, step)
			ctx := t.Context()
			vote := func(user int, decision string) error {
				_, _, err := e.approvalService.Decide(ctx, req.ID, user, decision, "", DecideOptions{})
				return err
			}
			start := make(chan struct{})
			var ready sync.WaitGroup
			ready.Add(2)
			results := make(chan error, 2)
			run := func(op func() error) {
				ready.Done()
				<-start
				results <- op()
			}
			go run(func() error { return vote(e.approver1, "approve") })
			go run(func() error {
				switch other {
				case "cancel":
					return e.approvalService.Cancel(ctx, req.ID, e.requestor, "", "manual")
				case "escalate":
					return e.approvalService.Escalate(ctx, req.StepInstances[0].ID, e.requestor, "manual")
				case "quorum":
					return vote(e.approver2, "approve")
				default:
					return vote(e.approver2, "reject")
				}
			})
			ready.Wait()
			close(start)
			stale := 0
			for range 2 {
				if err := <-results; err != nil {
					if !strings.Contains(err.Error(), "not pending") {
						t.Errorf("competing operation: %v", err)
					}
					stale++
				}
			}
			if (other == "reject" && stale != 1) || (other == "quorum" && stale != 0) {
				t.Fatalf("unexpected stale votes: %d", stale)
			}
			full, err := e.approvalService.GetRequest(ctx, req.ID)
			if err != nil {
				t.Fatal(err)
			}
			want := map[string]int{"approved": e.statusApprovedID, "rejected": e.statusRejectedID, "cancelled": e.statusOpenID}
			if want[full.Status] != e.itemStatusID() || (other == "quorum" && full.Status != "approved") {
				t.Fatalf("state diverged: %+v, status %d", full, e.itemStatusID())
			}
			var terminal, votes, history int
			for _, d := range full.Decisions {
				switch d.Decision {
				case models.ApprovalDecisionCompleted, models.ApprovalDecisionCancel:
					terminal++
				case models.ApprovalDecisionApprove, models.ApprovalDecisionReject:
					votes++
				}
			}
			if err := e.db.QueryRow(`SELECT COUNT(*) FROM item_history WHERE item_id=? AND field_name='status_id' AND old_value=?`, e.itemID, fmt.Sprint(e.statusReviewID)).Scan(&history); err != nil {
				t.Fatal(err)
			}
			wantVotes := 1
			if other == "quorum" {
				wantVotes = 2
			} else if full.Status == "cancelled" || (other == "escalate" && full.Status == "rejected") {
				wantVotes = 0
			}
			if terminal != 1 || history != 1 || votes != wantVotes {
				t.Fatalf("terminal events=%d, votes=%d, status changes=%d: %+v", terminal, votes, history, full.Decisions)
			}
		})
	}
}

func (e *approvalTestEnv) gateRejection(t *testing.T, req *models.ApprovalRequest, withStep bool) {
	t.Helper()
	ctx := t.Context()
	repo := repository.NewApprovalSetRepository(e.db)
	retry := e.insertTransition(e.workflowID, e.statusRejectedID, e.statusReviewID)
	reset := e.insertTransition(e.workflowID, e.statusRejectedID, e.statusOpenID)
	if err := database.WithTx(e.db, func(tx database.Tx) error {
		review, err := repo.FindStatusByIDInTx(ctx, tx, req.ApprovalSetStatusID)
		if err != nil {
			return err
		}
		id, err := repo.CreateStatus(ctx, tx, &models.ApprovalSetStatus{
			ApprovalSetID: review.ApprovalSetID, StatusID: e.statusRejectedID,
			ApproveTransitionID: retry, DenyTransitionID: reset,
		})
		if err != nil || !withStep {
			return err
		}
		return repo.CreateStep(ctx, tx, id, models.ApprovalStep{Name: "Check rejection", ApproverSource: "user", ApproverUserID: &e.approver3})
	}); err != nil {
		t.Fatal(err)
	}
}

func TestApprovalBrokenSuccessorRollsBackDecision(t *testing.T) {
	t.Parallel()
	e := approvalRuntime(t)
	req := e.pendingReview(t, userStep(0, "Review", e.approver1))
	// A legacy template with no steps cannot be created through the editor.
	e.gateRejection(t, req, false)
	_, _, err := e.approvalService.Decide(t.Context(), req.ID, e.approver1, "reject", "", DecideOptions{})
	if err == nil || !strings.Contains(err.Error(), "has no steps") {
		t.Fatalf("expected broken destination: %v", err)
	}
	pending, err := e.approvalService.GetPendingForItem(t.Context(), e.itemID)
	if err != nil || pending == nil || pending.ID != req.ID || pending.StepInstances[0].Status != "pending" || len(pending.Decisions) != 1 || e.itemStatusID() != e.statusReviewID {
		t.Fatalf("partial decision persisted: %+v (%v), status %d", pending, err, e.itemStatusID())
	}
}

func TestApprovalSweeperOnlyAdvancesDueStartedSteps(t *testing.T) {
	t.Parallel()
	e := approvalRuntime(t)
	first := userStep(0, "Initial", e.approver1)
	first.escalateAction = "skip_step"
	first.escalateAfter = approvalIntPtr(1)
	second := userStep(1, "Final", e.approver2)
	second.escalateAction = "auto_reject"
	second.escalateAfter = approvalIntPtr(1)
	req := e.pendingReview(t, first, second)
	e.gateRejection(t, req, true)
	ctx := t.Context()
	svc := e.approvalService
	sweep := NewApprovalEscalationSweeper(e.db, svc, ApprovalEscalationSweeperConfig{})
	due := func(id int) {
		t.Helper()
		if err := database.WithTx(e.db, func(tx database.Tx) error {
			_, err := tx.Exec(`UPDATE approval_step_instances SET escalation_due_at=? WHERE id=?`, time.Now().UTC().Add(-48*time.Hour), id)
			return err
		}); err != nil {
			t.Fatal(err)
		}
	}
	check := func(status string, active int) {
		t.Helper()
		full, err := svc.GetRequest(ctx, req.ID)
		if err != nil {
			t.Fatal(err)
		}
		if full.Status != status || (active >= 0 && (full.StepInstances[active].StartedAt == nil || full.StepInstances[active].Status != "pending")) {
			t.Fatalf("after sweep: %+v", full)
		}
	}
	sweep.tick()
	check("pending", 0)
	if err := svc.RefreshApprovers(ctx, req.StepInstances[1].ID, e.requestor, ""); err == nil || !strings.Contains(err.Error(), "not pending") {
		t.Fatalf("future reviewer pool should not be activated: %v", err)
	}
	if err := svc.Escalate(ctx, req.StepInstances[1].ID, e.requestor, "manual"); err != nil {
		t.Fatal(err)
	}
	check("pending", 0)
	due(req.StepInstances[0].ID)
	sweep.tick()
	check("pending", 1)
	due(req.StepInstances[1].ID)
	sweep.tick()
	sweep.tick()
	check("rejected", -1)
	if e.itemStatusID() != e.statusRejectedID || sweep.stepsEscalated != 2 || sweep.errors != 0 {
		t.Fatalf("status %d, escalations %d, failures %d", e.itemStatusID(), sweep.stepsEscalated, sweep.errors)
	}
	next, err := svc.GetPendingForItem(ctx, e.itemID)
	if err != nil || next == nil || next.StatusID != e.statusRejectedID || next.TriggeredByUserID != e.requestor || next.FromStatusID == nil || *next.FromStatusID != e.statusReviewID {
		t.Fatalf("automatic rejection successor: %+v (%v)", next, err)
	}
}
