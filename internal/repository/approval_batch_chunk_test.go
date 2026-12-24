//go:build test

package repository

import (
	"testing"

	"windshift/internal/models"
	"windshift/internal/testutils"
)

func TestApprovalBatchHydrationChunksToBindLimits(t *testing.T) {
	tdb := testutils.CreateTestDB(t, true)
	t.Cleanup(func() { _ = tdb.Close() })
	data := tdb.SeedTestData(t)
	db := tdb.GetDatabase()

	channelID := testutils.InsertID(t, db, `
		INSERT INTO channels (name, type, direction, status)
		VALUES ('Bind limit portal', 'portal', 'inbound', 'enabled')
	`)
	itemID := testutils.InsertID(t, db, `
		INSERT INTO items (workspace_id, title, frac_index, channel_id)
		VALUES (?, 'Approval inbox item', ?, ?)
	`, data.WorkspaceID, testutils.NextTestFracIndex(), channelID)
	workflowID := testutils.InsertID(t, db, `INSERT INTO workflows (name) VALUES ('Chunked approvals')`)
	transitionID := testutils.InsertID(t, db, `
		INSERT INTO workflow_transitions (workflow_id, from_status_id, to_status_id)
		VALUES (?, ?, ?)
	`, workflowID, data.StatusID, data.StatusID)
	approvalSetID := testutils.InsertID(t, db, `
		INSERT INTO approval_sets (name, workflow_id) VALUES ('Chunked set', ?)
	`, workflowID)
	approvalSetStatusID := testutils.InsertID(t, db, `
		INSERT INTO approval_set_statuses (approval_set_id, status_id, approve_transition_id, deny_transition_id)
		VALUES (?, ?, ?, ?)
	`, approvalSetID, data.StatusID, transitionID, transitionID)
	approvalStepID := testutils.InsertID(t, db, `
		INSERT INTO approval_steps (approval_set_status_id, display_order, name, approver_source, approver_user_id)
		VALUES (?, 0, 'Approver', 'user', ?)
	`, approvalSetStatusID, data.UserID)
	requestID := testutils.InsertID(t, db, `
		INSERT INTO approval_requests (item_id, approval_set_status_id, status_id, triggered_by_user_id, status)
		VALUES (?, ?, ?, ?, 'pending')
	`, itemID, approvalSetStatusID, data.StatusID, data.UserID)
	stepInstanceID := testutils.InsertID(t, db, `
		INSERT INTO approval_step_instances (approval_request_id, approval_step_id, display_order, status)
		VALUES (?, ?, 0, 'pending')
	`, requestID, approvalStepID)
	approverID := testutils.InsertID(t, db, `
		INSERT INTO approval_step_approvers (approval_step_instance_id, user_id, is_active)
		VALUES (?, ?, true)
	`, stepInstanceID, data.UserID)

	total := 33_000
	if testutils.IsPostgres() {
		total = 66_000
	}
	ids := make([]int, 0, total+1)
	for i := 0; i < total; i++ {
		ids = append(ids, 1_000_000+i)
	}
	ids = append(ids, requestID)

	repo := NewApprovalRepository(db)
	requests, err := repo.FindFullRequestsByIDsInChannel(t.Context(), ids, channelID)
	if err != nil {
		t.Fatalf("FindFullRequestsByIDsInChannel with %d ids: %v", len(ids), err)
	}
	if len(requests) != 1 || requests[0].ID != requestID {
		t.Fatalf("requests = %+v, want only request %d", requests, requestID)
	}
	if len(requests[0].StepInstances) != 1 || len(requests[0].StepInstances[0].Approvers) != 1 ||
		requests[0].StepInstances[0].Approvers[0].ID != approverID {
		t.Fatalf("hydrated request = %+v, want step approver %d", requests[0], approverID)
	}

	steps := make([]models.ApprovalStepInstance, 0, total+1)
	for i := 0; i < total; i++ {
		steps = append(steps, models.ApprovalStepInstance{ID: 2_000_000 + i})
	}
	steps = append(steps, models.ApprovalStepInstance{ID: stepInstanceID})
	if err := repo.populateStepApprovers(t.Context(), steps); err != nil {
		t.Fatalf("populateStepApprovers with %d steps: %v", len(steps), err)
	}
	got := steps[len(steps)-1]
	if len(got.Approvers) != 1 || got.Approvers[0].ID != approverID {
		t.Fatalf("real step approvers = %+v, want approver %d", got.Approvers, approverID)
	}
}
