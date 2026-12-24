//go:build test

package services

import (
	"context"
	"reflect"
	"testing"
	"time"

	"windshift/internal/models"
	"windshift/internal/testutils"
)

func TestTimelinePageHydratesInBoundedBatchQueries(t *testing.T) {
	ctx := context.Background()
	env := newApprovalTestEnv(t)
	env.createApprovalSet(approvalSetSpec{
		stepMode: models.ApprovalStepModeSequential,
		steps:    []approvalStepSpec{userStep(0, "First", env.approver1)},
	})
	pending, err := env.approvalService.RequestApproval(ctx, env.itemID, env.statusReviewID, env.statusOpenID, env.requestor)
	if err != nil {
		t.Fatalf("RequestApproval: %v", err)
	}
	var approvalStepID int
	if err := env.db.QueryRow(`SELECT id FROM approval_steps WHERE approval_set_status_id = ? ORDER BY display_order LIMIT 1`, pending.ApprovalSetStatusID).Scan(&approvalStepID); err != nil {
		t.Fatalf("load approval step: %v", err)
	}

	base := time.Date(2026, time.September, 1, 10, 0, 0, 0, time.UTC)
	if _, err := env.db.ExecWrite(`UPDATE approval_requests SET created_at = ? WHERE id = ?`, base, pending.ID); err != nil {
		t.Fatal(err)
	}
	times := []time.Time{base.Add(time.Minute), base.Add(2 * time.Minute), base.Add(2 * time.Minute), base.Add(3 * time.Minute)}
	requestIDs := []int{pending.ID}
	for i, createdAt := range times {
		var requestID int
		if err := env.db.QueryRowWrite(`
			INSERT INTO approval_requests
				(item_id, approval_set_status_id, status_id, triggered_by_user_id, status, created_at)
			VALUES (?, ?, ?, ?, 'approved', ?) RETURNING id
		`, env.itemID, pending.ApprovalSetStatusID, env.statusReviewID, env.requestor, createdAt).Scan(&requestID); err != nil {
			t.Fatalf("insert request %d: %v", i, err)
		}
		requestIDs = append(requestIDs, requestID)
		var firstStep, secondStep int
		// Insert out of display order to prove hydration sorts steps.
		if err := env.db.QueryRowWrite(`
			INSERT INTO approval_step_instances (approval_request_id, approval_step_id, display_order, status)
			VALUES (?, ?, 1, 'approved') RETURNING id
		`, requestID, approvalStepID).Scan(&secondStep); err != nil {
			t.Fatal(err)
		}
		if err := env.db.QueryRowWrite(`
			INSERT INTO approval_step_instances (approval_request_id, approval_step_id, display_order, status)
			VALUES (?, ?, 0, 'approved') RETURNING id
		`, requestID, approvalStepID).Scan(&firstStep); err != nil {
			t.Fatal(err)
		}
		for _, stepID := range []int{firstStep, secondStep} {
			if _, err := env.db.ExecWrite(`
				INSERT INTO approval_step_approvers (approval_step_instance_id, user_id, is_active)
				VALUES (?, ?, true), (?, ?, true)
			`, stepID, env.approver1, stepID, env.approver2); err != nil {
				t.Fatal(err)
			}
		}
		decisionTime := createdAt.Add(time.Second)
		if _, err := env.db.ExecWrite(`
			INSERT INTO approval_decisions (approval_request_id, actor_user_id, decision, comment, created_at)
			VALUES (?, ?, 'approve', ?, ?), (?, ?, 'comment', 'note', ?)
		`, requestID, env.approver1, "ok", decisionTime, requestID, env.approver2, decisionTime); err != nil {
			t.Fatal(err)
		}
	}

	counting := testutils.CountQueries(env.db)
	service := NewApprovalService(counting, env.leaveRepo, env.workflowService)

	ids, total, err := service.runtimeRepo.FindRequestIDsForItemPage(ctx, env.itemID, 10, 0)
	if err != nil {
		t.Fatalf("FindRequestIDsForItemPage: %v", err)
	}
	if total != len(requestIDs) {
		t.Fatalf("total = %d, want %d", total, len(requestIDs))
	}
	wantOrder := []int{requestIDs[4], requestIDs[3], requestIDs[2], requestIDs[1], requestIDs[0]}
	if !reflect.DeepEqual(ids, wantOrder) {
		t.Fatalf("timeline order = %v, want %v (created_at DESC, id DESC)", ids, wantOrder)
	}

	counting.ResetQueries()
	page, pageTotal, err := service.GetTimelineForItemPage(ctx, env.itemID, 10, 0)
	if err != nil {
		t.Fatalf("GetTimelineForItemPage: %v", err)
	}
	if pageTotal != total || len(page) != len(requestIDs) {
		t.Fatalf("page total/len = %d/%d, want %d/%d", pageTotal, len(page), total, len(requestIDs))
	}
	if counting.Queries() > 6 {
		t.Fatalf("hydrated timeline page issued %d queries, want at most 6\n%s", counting.Queries(), queryTextsForApprovalBatch(counting))
	}
	for i, got := range page {
		if got.ID != wantOrder[i] {
			t.Fatalf("page[%d] request id = %d, want %d", i, got.ID, wantOrder[i])
		}
		single, err := env.approvalService.GetRequest(ctx, got.ID)
		if err != nil {
			t.Fatalf("GetRequest(%d): %v", got.ID, err)
		}
		if !reflect.DeepEqual(got, single) {
			t.Fatalf("batch request %d != single request\nbatch:  %#v\nsingle: %#v", got.ID, got, single)
		}
		if len(got.StepInstances) == 0 {
			t.Fatalf("request %d missing step instances", got.ID)
		}
		wantApprovers := 2
		if got.ID == pending.ID {
			wantApprovers = 1
		}
		for _, step := range got.StepInstances {
			if len(step.Approvers) != wantApprovers {
				t.Fatalf("request %d step %d approvers = %+v, want %d", got.ID, step.ID, step.Approvers, wantApprovers)
			}
			for i := 1; i < len(step.Approvers); i++ {
				if step.Approvers[i-1].ID >= step.Approvers[i].ID {
					t.Fatalf("request %d step %d approvers not ascending by id: %+v", got.ID, step.ID, step.Approvers)
				}
			}
		}
		if got.ID != pending.ID && len(got.Decisions) != 2 {
			t.Fatalf("request %d decisions = %+v, want 2", got.ID, got.Decisions)
		}
	}
}

func TestInboxPageHydratesInBoundedBatchQueries(t *testing.T) {
	ctx := context.Background()
	env := newApprovalTestEnv(t)
	env.createApprovalSet(approvalSetSpec{
		stepMode: models.ApprovalStepModeSequential,
		steps:    []approvalStepSpec{userStep(0, "First", env.approver1)},
	})
	var requestIDs []int
	for i := 0; i < 5; i++ {
		created, err := CreateItem(env.db, ItemCreationParams{
			WorkspaceID: env.workspaceID,
			ItemTypeID:  &env.itemTypeID,
			Title:       "Inbox item",
			StatusID:    &env.statusReviewID,
			AssigneeID:  &env.approver1,
			CreatorID:   &env.requestor,
		})
		if err != nil {
			t.Fatalf("create item %d: %v", i, err)
		}
		req, err := env.approvalService.GetPendingForItem(ctx, int(created))
		if err != nil || req == nil {
			t.Fatalf("initial approval for item %d: %+v, %v", i, req, err)
		}
		requestIDs = append(requestIDs, req.ID)
	}

	counting := testutils.CountQueries(env.db)
	service := NewApprovalService(counting, env.leaveRepo, env.workflowService)
	counting.ResetQueries()
	page, total, err := service.GetForUserPage(ctx, env.approver1, "pending", 10, 0)
	if err != nil {
		t.Fatalf("GetForUserPage: %v", err)
	}
	if total != 5 || len(page) != 5 {
		t.Fatalf("inbox total/len = %d/%d, want 5/5", total, len(page))
	}
	if counting.Queries() > 6 {
		t.Fatalf("inbox page issued %d queries, want at most 6\n%s", counting.Queries(), queryTextsForApprovalBatch(counting))
	}
	for i := 0; i < len(page); i++ {
		want := requestIDs[len(requestIDs)-1-i]
		if page[i].ID != want {
			t.Fatalf("inbox[%d] id = %d, want %d (id DESC)", i, page[i].ID, want)
		}
		if len(page[i].StepInstances) == 0 {
			t.Fatalf("inbox[%d] missing step instances", i)
		}
	}
}

func queryTextsForApprovalBatch(counting *testutils.QueryCountingDB) string {
	out := ""
	for _, query := range counting.QueryTexts() {
		out += "\n---\n" + query
	}
	return out
}
