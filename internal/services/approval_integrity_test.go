//go:build test

package services

import (
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"windshift/internal/database"
	"windshift/internal/models"
	"windshift/internal/repository"
	"windshift/internal/testutils"
)

func (e *approvalTestEnv) vote(t *testing.T, id, user int, decision string) *models.ApprovalRequest {
	t.Helper()
	_, req, err := e.approvalService.Decide(t.Context(), id, user, decision, "", DecideOptions{})
	if err != nil {
		t.Fatal(err)
	}
	return req
}

func TestApprovalIntegrityEntryRollback(t *testing.T) {
	t.Parallel()
	e := approvalRuntime(t)
	req := e.pendingReview(t, userStep(0, "Review", e.approver1))
	mustExec(t, e.db, `INSERT INTO approval_set_statuses (approval_set_id,status_id,approve_transition_id,deny_transition_id) SELECT approval_set_id,?,?,? FROM approval_set_statuses WHERE id=?`, e.statusOpenID, e.transitionOpenToReview, e.insertTransition(e.workflowID, e.statusOpenID, e.statusRejectedID), req.ApprovalSetStatusID)
	result, err := e.workflowService.PerformTransition(t.Context(), PerformTransitionRequest{ItemID: e.itemID, ToStatusID: e.statusOpenID, ActorUserID: e.requestor}, repository.NewItemRepository(e.db), nil, e.approvalService)
	if err == nil || !strings.Contains(err.Error(), "has no steps") || result != nil || e.itemStatusID() != e.statusReviewID {
		t.Fatalf("failed entry committed: result=%+v status=%d err=%v", result, e.itemStatusID(), err)
	}
	pending, err := e.approvalService.GetPendingForItem(t.Context(), e.itemID)
	if err != nil || pending == nil || pending.ID != req.ID || len(pending.Decisions) != 1 {
		t.Fatalf("previous approval lost: %+v %v", pending, err)
	}
}

func TestApprovalIntegrityInitialStatus(t *testing.T) {
	t.Parallel()
	e := approvalRuntime(t)
	e.createApprovalSet(approvalSetSpec{steps: []approvalStepSpec{userStep(0, "Review", e.approver1)}})
	mustExec(t, e.db, `INSERT INTO workflow_transitions (workflow_id,to_status_id) VALUES (?,?)`, e.workflowID, e.statusReviewID)
	for _, status := range []*int{nil, &e.statusReviewID} {
		id, err := CreateItem(e.db, ItemCreationParams{WorkspaceID: e.workspaceID, ItemTypeID: &e.itemTypeID, Title: "Initial review", StatusID: status, CreatorID: &e.requestor, ValidatingUserID: e.requestor})
		if err != nil {
			t.Fatal(err)
		}
		req, err := e.approvalService.GetPendingForItem(t.Context(), int(id))
		if err != nil || req == nil || req.FromStatusID != nil || req.TriggeredByUserID != e.requestor {
			t.Fatalf("initial approval: %+v %v", req, err)
		}
		governance := NewGovernanceApplicationService(e.db, e.permService, nil, e.approvalService)
		if _, err := governance.CancelApproval(t.Context(), AuditActor{UserID: e.requestor}, req.ID, ""); !errors.Is(err, ErrGovernanceConflict) {
			t.Fatalf("initial approval cancellation: %v", err)
		}
		_, err = e.workflowService.PerformTransition(t.Context(), PerformTransitionRequest{ItemID: int(id), ToStatusID: e.statusApprovedID, ActorUserID: e.requestor}, repository.NewItemRepository(e.db), nil, nil)
		assertTransitionRejectionCode(t, err, "approval_must_decide")
		if result := e.vote(t, req.ID, e.approver1, "approve"); result.Status != "approved" {
			t.Fatal(result.Status)
		}
	}
}

func TestApprovalIntegrityPortalCreation(t *testing.T) {
	t.Parallel()
	e := approvalRuntime(t)
	customer := approvalPortalCustomer(t, e, "Submitter", "submit@example.org")
	e.createApprovalSet(approvalSetSpec{steps: []approvalStepSpec{{name: "Confirm", source: "creator", allowSelf: true}}})
	mustExec(t, e.db, `INSERT INTO workflow_transitions (workflow_id,to_status_id) VALUES (?,?)`, e.workflowID, e.statusReviewID)
	mustExec(t, e.db, `UPDATE statuses SET name='Review' WHERE id=?`, e.statusReviewID)
	channel := testutils.InsertID(t, e.db, `INSERT INTO channels (name, type, direction, status) VALUES ('Portal', 'portal', 'inbound', 'enabled')`)
	id, err := CreateSubmittedItem(e.db, SubmittedItemInput{WorkspaceID: e.workspaceID, ValidationResult: &RequestTypeValidationResult{ItemTypeID: &e.itemTypeID}, Title: "Portal submission", CreatorCustomerID: &customer, ChannelID: channel, Source: "portal"})
	if err != nil {
		t.Fatal(err)
	}
	req, err := e.approvalService.GetPendingForItem(t.Context(), int(id))
	if err != nil || req == nil || req.TriggeredByUserID != 0 {
		t.Fatalf("portal entry: %+v %v", req, err)
	}
	_, result, err := e.approvalService.DecideAsCustomer(t.Context(), req.ID, customer, "approve", "", DecideOptions{})
	if err != nil || result.Status != "approved" {
		t.Fatalf("portal outcome: %+v %v", result, err)
	}
}

func TestApprovalIntegrityUpgrade(t *testing.T) {
	t.Parallel()
	e := approvalRuntime(t)
	req := e.pendingReview(t, userStep(0, "Review", e.approver1))
	if _, _, err := e.approvalService.Decide(t.Context(), req.ID, e.approver1, "comment", "retain this", DecideOptions{}); err != nil {
		t.Fatal(err)
	}
	for _, m := range database.Catalog {
		if m.Version != "20261218_approval_trigger_nullable" {
			continue
		}
		if testutils.IsPostgres() {
			mustExec(t, e.db, `ALTER TABLE approval_requests ALTER COLUMN triggered_by_user_id SET NOT NULL`)
			mustExec(t, e.db, m.Postgres)
		} else if err := m.ApplySQLite(e.db); err != nil {
			t.Fatal(err)
		}
		got, err := e.approvalService.GetPendingForItem(t.Context(), e.itemID)
		if err != nil || got == nil || got.ID != req.ID || got.TriggeredByUserID != e.requestor || len(got.Decisions) != 2 || got.Decisions[1].Comment != "retain this" {
			t.Fatalf("upgrade lost request: %+v %v", got, err)
		}
		if got := e.vote(t, req.ID, e.approver1, "approve"); got.Status != "approved" {
			t.Fatal(got.Status)
		}
		return
	}
	t.Fatal("missing approval migration")
}

func TestApprovalIntegrityHistory(t *testing.T) {
	t.Parallel()
	for _, status := range []string{"pending", "approved", "rejected", "cancelled"} {
		t.Run(status, func(t *testing.T) {
			e := approvalRuntime(t)
			req := e.pendingReview(t, userStep(0, "Review", e.approver1))
			if status == "cancelled" {
				if err := e.approvalService.Cancel(t.Context(), req.ID, e.requestor, "", "manual"); err != nil {
					t.Fatal(err)
				}
			} else if status != "pending" {
				e.vote(t, req.ID, e.approver1, map[string]string{"approved": "approve", "rejected": "reject"}[status])
			} else if _, _, err := e.approvalService.Decide(t.Context(), req.ID, e.approver1, "comment", "pending", DecideOptions{}); err != nil {
				t.Fatal(err)
			}
			inbox, total, err := e.approvalService.GetForUserPage(t.Context(), e.approver1, status, 10, 0)
			if err != nil || total != 1 || len(inbox) != 1 || inbox[0].ID != req.ID {
				t.Errorf("inbox: %+v %d %v", inbox, total, err)
			}
			other, err := e.approvalService.GetForUser(t.Context(), e.approver2, status)
			if err != nil || len(other) != 0 {
				t.Fatalf("unrelated user's history: %+v %v", other, err)
			}
			workflows := repository.NewWorkflowRepository(e.db)
			if _, err := workflows.ReplaceTransitions(e.workflowID, nil); !errors.Is(err, repository.ErrWorkflowApprovalHistory) {
				t.Errorf("replace transitions: %v", err)
			}
			if _, err := workflows.Delete(e.workflowID); !errors.Is(err, repository.ErrWorkflowApprovalHistory) {
				t.Errorf("delete workflow: %v", err)
			}
			full, err := e.approvalService.GetRequest(t.Context(), req.ID)
			if err != nil || full.Status != status || len(full.Decisions) < 2 {
				t.Fatalf("history lost: %+v %v", full, err)
			}
		})
	}
}

func TestApprovalIntegritySteps(t *testing.T) {
	t.Parallel()
	t.Run("tied sequential orders", func(t *testing.T) {
		e := approvalRuntime(t)
		req := e.pendingReview(t, userStep(0, "A", e.approver1), userStep(0, "B", e.approver2))
		if got := e.vote(t, req.ID, e.approver1, "approve"); got.Status != "pending" || got.StepInstances[1].StartedAt == nil {
			t.Fatal("second step skipped")
		}
		if got := e.vote(t, req.ID, e.approver2, "approve"); got.Status != "approved" {
			t.Fatal(got.Status)
		}
	})
	for _, skip := range []bool{false, true} {
		t.Run(map[bool]string{true: "parallel skip", false: "overlapping parallel voters"}[skip], func(t *testing.T) {
			e := approvalRuntime(t)
			role := e.insertApprovalRole(e.approver1, e.approver2)
			e.createApprovalSet(approvalSetSpec{stepMode: "parallel", steps: []approvalStepSpec{
				{name: "A", source: "role", roleID: &role, quorumMode: "all", escalateAction: "skip_step"},
				userStep(1, "B", e.approver1),
			}})
			req, err := e.approvalService.RequestApproval(t.Context(), e.itemID, e.statusReviewID, e.statusOpenID, e.requestor)
			if err != nil {
				t.Fatal(err)
			}
			if skip {
				if err := e.approvalService.Escalate(t.Context(), req.StepInstances[0].ID, e.requestor, "manual"); err != nil {
					t.Fatal(err)
				}
			} else {
				e.vote(t, req.ID, e.approver1, "approve")
			}
			got := e.vote(t, req.ID, e.approver1, "approve")
			if !skip {
				if got.StepInstances[1].Status != "approved" || got.Status != "pending" {
					t.Fatalf("wrong step: %+v", got)
				}
				got = e.vote(t, req.ID, e.approver2, "approve")
			}
			if got.Status != "approved" || e.itemStatusID() != e.statusApprovedID {
				t.Fatalf("stuck: %+v", got)
			}
		})
	}
}

func TestApprovalIntegrityDelegation(t *testing.T) {
	t.Parallel()
	for _, target := range []string{"initiator", "prior voter"} {
		t.Run(target, func(t *testing.T) {
			e := approvalRuntime(t)
			role := e.insertApprovalRole(e.approver1, e.approver2)
			req := e.pendingReview(t, approvalStepSpec{name: "All", source: "role", roleID: &role, quorumMode: "all"})
			e.vote(t, req.ID, e.approver1, "approve")
			user, want := e.requestor, "self-approval is not allowed for this step"
			if target == "prior voter" {
				user, want = e.approver1, "delegate has already voted on this step"
			}
			if err := e.approvalService.Delegate(t.Context(), req.ID, e.approver2, user, ""); err == nil || err.Error() != want {
				t.Fatalf("delegation to %s: got %v, want %s", target, err, want)
			}
			if got := e.vote(t, req.ID, e.approver2, "approve"); got.Status != "approved" {
				t.Fatalf("lost original vote after failed delegation: %s", got.Status)
			}
		})
	}
}

func TestApprovalIntegrityQuorum(t *testing.T) {
	t.Parallel()
	t.Run("refresh leaves only split voters", func(t *testing.T) {
		e := approvalRuntime(t)
		role := e.insertApprovalRole(e.approver1, e.approver2, e.approver3)
		req := e.pendingReview(t, approvalStepSpec{name: "All", source: "role", roleID: &role, quorumMode: "all", rejection: "requires_quorum_to_fail"})
		e.vote(t, req.ID, e.approver1, "approve")
		e.vote(t, req.ID, e.approver2, "reject")
		mustExec(t, e.db, `DELETE FROM user_workspace_roles WHERE user_id=? AND role_id=?`, e.approver3, role)
		if err := e.approvalService.RefreshApprovers(t.Context(), req.StepInstances[0].ID, e.requestor, ""); err != nil {
			t.Fatal(err)
		}
		if e.itemStatusID() != e.statusRejectedID {
			t.Fatal("refresh left a split vote pending with no eligible voters")
		}
	})
	t.Run("escalation retains only a prior voter", func(t *testing.T) {
		e := approvalRuntime(t)
		role := e.insertApprovalRole(e.approver1, e.approver2)
		req := e.pendingReview(t, approvalStepSpec{name: "All", source: "role", roleID: &role, quorumMode: "all", escalateAction: "reassign", escalateTarget: "user", escalateUserID: &e.approver1})
		e.vote(t, req.ID, e.approver1, "approve")
		if err := e.approvalService.Escalate(t.Context(), req.StepInstances[0].ID, e.requestor, "manual"); err != nil {
			t.Fatal(err)
		}
		if e.itemStatusID() != e.statusApprovedID {
			t.Fatal("reassignment requires a duplicate vote")
		}
	})
	t.Run("fixed minimum", func(t *testing.T) {
		e := approvalRuntime(t)
		step := userStep(0, "Two", e.approver1)
		step.quorumMode, step.quorumCount = "count", approvalIntPtr(2)
		req := e.pendingReview(t, step)
		if got := e.vote(t, req.ID, e.approver1, "approve"); got.Status != "pending" || e.itemStatusID() != e.statusReviewID {
			t.Fatal("count reduced to available users")
		}
	})
	t.Run("exhausted split", func(t *testing.T) {
		e := approvalRuntime(t)
		role := e.insertApprovalRole(e.approver1, e.approver2)
		req := e.pendingReview(t, approvalStepSpec{name: "All", source: "role", roleID: &role, quorumMode: "all", rejection: "requires_quorum_to_fail"})
		if got := e.vote(t, req.ID, e.approver1, "reject"); got.Status != "pending" {
			t.Fatal(got.Status)
		}
		if got := e.vote(t, req.ID, e.approver2, "approve"); got.Status != "rejected" || e.itemStatusID() != e.statusRejectedID {
			t.Fatal("exhausted split not denied")
		}
	})
	t.Run("replaced vote", func(t *testing.T) {
		e := approvalRuntime(t)
		role := e.insertApprovalRole(e.approver1, e.approver2)
		req := e.pendingReview(t, approvalStepSpec{name: "All", source: "role", roleID: &role, quorumMode: "all"})
		e.vote(t, req.ID, e.approver1, "approve")
		mustExec(t, e.db, `UPDATE user_workspace_roles SET user_id=? WHERE user_id=? AND role_id=?`, e.approver3, e.approver1, role)
		if err := e.approvalService.RefreshApprovers(t.Context(), req.StepInstances[0].ID, e.requestor, ""); err != nil {
			t.Fatal(err)
		}
		if got := e.vote(t, req.ID, e.approver2, "approve"); got.Status != "pending" {
			t.Fatal("removed vote counted")
		}
		if got := e.vote(t, req.ID, e.approver3, "approve"); got.Status != "approved" {
			t.Fatal(got.Status)
		}
	})
}

func TestApprovalIntegrityLeave(t *testing.T) {
	t.Parallel()
	t.Run("missing assignee does not skip early", func(t *testing.T) {
		e := approvalRuntime(t)
		mustExec(t, e.db, `UPDATE items SET assignee_id=NULL WHERE id=?`, e.itemID)
		req := e.pendingReview(t, approvalStepSpec{name: "Assignee", source: "assignee", onLeave: "skip", escalateAfter: approvalIntPtr(48), escalateAction: "skip_step"})
		NewApprovalEscalationSweeper(e.db, e.approvalService, ApprovalEscalationSweeperConfig{}).tick()
		full, err := e.approvalService.GetRequest(t.Context(), req.ID)
		if err != nil || full.Status != "pending" {
			t.Fatalf("unassigned step skipped: %+v %v", full, err)
		}
	})
	for _, tc := range []struct {
		name, strategy string
		noSubstitute   bool
	}{
		{"skip", "skip", false},
		{"missing substitute with escalation", "use_substitute", true},
		{"substitute already in pool", "use_substitute", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := approvalRuntime(t)
			now := time.Now().UTC()
			substitute := &e.approver2
			if tc.noSubstitute {
				substitute = nil
			}
			mustExec(t, e.db, `INSERT INTO user_leave_periods (user_id,substitute_user_id,start_date,end_date,reason,is_active,created_at,updated_at) VALUES (?,?,?,?,'leave',true,?,?)`, e.approver1, substitute, now.Add(-24*time.Hour), now.Add(24*time.Hour), now, now)
			step := userStep(0, "Leave", e.approver1)
			step.onLeave = tc.strategy
			if tc.strategy == "skip" || tc.noSubstitute {
				step.escalateAfter, step.escalateAction = approvalIntPtr(48), "auto_reject"
				req := e.pendingReview(t, step)
				NewApprovalEscalationSweeper(e.db, e.approvalService, ApprovalEscalationSweeperConfig{}).tick()
				full, err := e.approvalService.GetRequest(t.Context(), req.ID)
				if err != nil || full.Status != "rejected" {
					t.Fatalf("empty pool waiting on timer: %+v %v", full, err)
				}
				return
			}
			role := e.insertApprovalRole(e.approver1, e.approver2)
			step.source, step.roleID, step.quorumMode = "role", &role, "all"
			req := e.pendingReview(t, step)
			if len(req.StepInstances[0].Approvers) != 1 || e.vote(t, req.ID, e.approver2, "approve").Status != "approved" {
				t.Fatal("substitute counted twice")
			}
		})
	}
}

func TestApprovalIntegritySettings(t *testing.T) {
	t.Parallel()
	step := models.ApprovalStep{Name: "Self", QuorumMode: "any", ApproverSource: "current_user"}
	if err := validateApprovalStep(step); err == nil {
		t.Error("accepted trigger user without self approval")
	}
	step.AllowSelfApproval = true
	if err := validateApprovalStep(step); err != nil {
		t.Fatal(err)
	}
	e := approvalRuntime(t)
	e.createApprovalSet(approvalSetSpec{steps: []approvalStepSpec{userStep(0, "Review", e.approver1)}})
	other := testutils.InsertID(t, e.db, `INSERT INTO workflows (name) VALUES ('alternate')`)
	mustExec(t, e.db, `UPDATE configuration_set_item_types SET workflow_id=? WHERE configuration_set_id=? AND item_type_id=?`, other, e.configurationSetID, e.itemTypeID)
	resolved, err := e.approvalService.GetApprovalSetIDForItem(t.Context(), e.workspaceID, &e.itemTypeID)
	if err != nil || resolved != nil {
		t.Fatalf("cross-workflow approval: %v %v", resolved, err)
	}
}

func TestApprovalIntegrityGroupPortability(t *testing.T) {
	t.Parallel()
	e := approvalRuntime(t)
	group := testutils.InsertID(t, e.db, `INSERT INTO groups (name) VALUES ('Release reviewers')`)
	e.createApprovalSet(approvalSetSpec{steps: []approvalStepSpec{{name: "Group", source: "group", escalateAction: "reassign", escalateTarget: "group", escalateAfter: approvalIntPtr(1)}}})
	mustExec(t, e.db, `UPDATE approval_steps SET approver_group_id=?, escalation_target_group_id=? WHERE name='Group'`, group, group)
	repo := repository.NewConfigurationSetRepository(e.db)
	tpl, err := NewConfigSetExportService(e.db, repo).Export(t.Context(), e.configurationSetID, nil)
	if err != nil {
		t.Fatal(err)
	}
	step := tpl.Payload.ApprovalSets[0].SetStatuses[0].Steps[0]
	if step.ApproverGroupName != "Release reviewers" || step.EscalationTargetGroupName != "Release reviewers" {
		t.Fatalf("export: %+v", step)
	}
	importer := NewConfigSetImportService(e.db, repo)
	newID, _, err := importer.Import(t.Context(), tpl)
	if err != nil {
		t.Fatal(err)
	}
	var primary, target int
	err = e.db.QueryRow(`SELECT st.approver_group_id,st.escalation_target_group_id FROM approval_steps st
		JOIN approval_set_statuses ss ON ss.id=st.approval_set_status_id
		JOIN configuration_sets cs ON cs.approval_set_id=ss.approval_set_id WHERE cs.id=?`, newID).Scan(&primary, &target)
	if err != nil || primary != group || target != group {
		t.Fatalf("imported groups: %d %d %v", primary, target, err)
	}
	expectInvalid := func(message string) {
		t.Helper()
		id, _, err := importer.Import(t.Context(), tpl)
		var validation *ServiceError
		if id != 0 || !errors.As(err, &validation) || validation.StatusCode != http.StatusBadRequest || !strings.Contains(validation.Message, message) {
			t.Errorf("expected invalid import with %q, got id=%d error=%T %v", message, id, err, err)
		}
	}
	imported := &tpl.Payload.ApprovalSets[0].SetStatuses[0].Steps[0]
	imported.EscalationTargetSource, imported.EscalationTargetGroupName = "current_user", ""
	expectInvalid("requires self-approval")
	mustExec(t, e.db, `INSERT INTO groups (name) VALUES ('RELEASE REVIEWERS')`)
	*imported = step
	expectInvalid("ambiguous group name")
}
