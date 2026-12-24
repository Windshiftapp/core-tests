package tests

import (
	"encoding/json"
	"fmt"
	"net/http"
	"testing"

	"windshift/internal/models"
)

func (e *conditionTestEnv) request(t *testing.T, method, path string, body any, status int, result any) {
	t.Helper()
	resp := MakeAuthRequest(t, e.server, method, path, body)
	defer resp.Body.Close()
	AssertStatusCode(t, resp, status)
	if resp.StatusCode != status {
		t.FailNow()
	}
	if result != nil {
		DecodeJSON(t, resp, result)
	}
}

func (e *conditionTestEnv) approvals(t *testing.T) []models.ApprovalRequest {
	t.Helper()
	var timeline []models.ApprovalRequest
	e.request(t, "GET", fmt.Sprintf("/v2/items/%d/approvals", e.itemID), nil, 200, &timeline)
	return timeline
}

func (e *conditionTestEnv) move(t *testing.T, to, status int, code string) {
	t.Helper()
	var result struct {
		Error struct {
			Code    string
			Details struct {
				RequestID int `json:"approval_request_id"`
			}
		}
	}
	e.request(t, "POST", fmt.Sprintf("/v2/items/%d/transition", e.itemID), map[string]int{"to_status_id": to}, status, &result)
	if result.Error.Code != code {
		t.Fatalf("transition to %d: code %q, want %q", to, result.Error.Code, code)
	}
	if code == "approval_must_decide" {
		var preview struct {
			Pending *struct{ ID int } `json:"pending_approval"`
		}
		e.request(t, "GET", fmt.Sprintf("/v2/items/%d/available-transitions", e.itemID), nil, 200, &preview)
		if preview.Pending == nil || preview.Pending.ID == 0 || preview.Pending.ID != result.Error.Details.RequestID {
			t.Fatalf("preview %+v disagrees with gated transition %+v", preview.Pending, result.Error)
		}
	}
}

func (e *conditionTestEnv) bindApprovalWorkflow(t *testing.T, overlap bool, reviewerField *int, entryRules []map[string]any) {
	t.Helper()
	o, r, d := e.openID, e.inProgressID, e.doneID
	routes := []map[string]any{
		{"from_status_id": nil, "to_status_id": o}, {"from_status_id": o, "to_status_id": r},
		{"from_status_id": r, "to_status_id": d}, {"from_status_id": r, "to_status_id": o},
		{"from_status_id": d, "to_status_id": o}, {"from_status_id": d, "to_status_id": r},
	}
	if overlap {
		routes = append(routes, map[string]any{"from_all_statuses": true, "to_status_id": d})
	}
	e.request(t, "PUT", fmt.Sprintf("/v2/workflows/%d/transitions", e.workflowID), map[string]any{"transitions": routes}, 200, &e.transitions)
	approve := e.findTransitionID(t, r, d)
	if overlap {
		approve = 0
		for _, edge := range e.transitions {
			if edge["from_all_statuses"] == true {
				approve = int(edge["id"].(float64))
			}
		}
	}
	user := lookupAdminUser(t, e.server).ID
	steps := []models.ApprovalStep{{Name: "Check", ApproverSource: "user", ApproverUserID: &user, AllowSelfApproval: true, QuorumMode: "any", OnLeaveStrategy: "keep"}}
	review := steps
	if reviewerField != nil {
		review = []models.ApprovalStep{{Name: "Reviewer", ApproverSource: "custom_field", ApproverFieldID: reviewerField, QuorumMode: "any", OnLeaveStrategy: "keep"}}
	}
	var set, condition struct{ ID int }
	e.request(t, "POST", "/v2/approval-sets", models.ApprovalSet{Name: "Review and sign-off", WorkflowID: e.workflowID, SetStatuses: []models.ApprovalSetStatus{
		{StatusID: r, ApproveTransitionID: approve, DenyTransitionID: e.findTransitionID(t, r, o), StepMode: "sequential", Steps: review},
		{StatusID: d, ApproveTransitionID: e.findTransitionID(t, d, o), DenyTransitionID: e.findTransitionID(t, d, r), StepMode: "sequential", Steps: steps},
	}}, 201, &set)
	e.request(t, "POST", "/v2/condition-sets", map[string]any{"name": "Entry and exit", "workflow_id": e.workflowID, "transition_conditions": []map[string]any{
		{"transition_id": e.findTransitionID(t, o, r), "logic_mode": "and", "conditions": entryRules},
		{"transition_id": e.findTransitionID(t, r, o), "logic_mode": "and", "conditions": []map[string]any{scriptRule("return false;", "validator", "blocked direct exit", 0)}},
	}}, 201, &condition)
	e.request(t, "PUT", fmt.Sprintf("/configuration-sets/%d", e.configSetID), map[string]any{"name": "Review", "is_default": true, "workflow_id": e.workflowID, "workspace_ids": []int{e.workspaceID}, "approval_set_id": set.ID, "condition_set_id": condition.ID}, 200, nil)
}

// Each server installs a process-wide transaction effects dispatcher, so these
// HTTP scenarios must not run concurrently with other server fixtures.
func TestApprovalConditionEntryAndDecisionChain(t *testing.T) {
	e := setupConditionTestData(t)
	e.bindApprovalWorkflow(t, false, nil, []map[string]any{
		scriptRule(`return item.title != "Hidden";`, "condition", "hidden", 0),
		scriptRule(`return item.title != "Invalid";`, "validator", "invalid", 1),
	})
	for _, tc := range []struct {
		title   string
		visible bool
	}{{"Hidden", false}, {"Invalid", true}} {
		e.request(t, "PATCH", fmt.Sprintf("/v2/items/%d", e.itemID), map[string]string{"title": tc.title}, 200, nil)
		current, opts := e.getAvailableTransitions(t)
		if current != "Open" || hasTransitionToStatus(opts, e.inProgressID) != tc.visible {
			t.Fatalf("%s: %s options %+v", tc.title, current, opts)
		}
		e.move(t, e.inProgressID, 400, "condition_blocked")
		if h := e.approvals(t); len(h) != 0 {
			t.Fatalf("blocked entry created approval: %+v", h)
		}
	}
	e.request(t, "PATCH", fmt.Sprintf("/v2/items/%d", e.itemID), map[string]string{"title": "Ready"}, 200, nil)
	e.move(t, e.inProgressID, 200, "")
	e.move(t, e.openID, 400, "condition_blocked")
	for i, tc := range []struct {
		vote, outcome string
		from, to      int
	}{
		{"approve", "approved", e.inProgressID, e.doneID},
		{"reject", "rejected", e.doneID, e.inProgressID},
		{"reject", "rejected", e.inProgressID, e.openID},
	} {
		h := e.approvals(t)
		if len(h) != i+1 || h[0].Status != "pending" || h[0].StatusID != tc.from {
			t.Fatalf("before %s: %+v", tc.vote, h)
		}
		e.request(t, "POST", fmt.Sprintf("/v2/approvals/%d/decisions", h[0].ID), map[string]string{"decision": tc.vote}, 200, nil)
		after := e.approvals(t)
		if tc.to != e.openID {
			if len(after) != len(h)+1 || after[0].StatusID != tc.to || after[0].FromStatusID == nil || *after[0].FromStatusID != tc.from || len(after[0].StepInstances) != 1 || len(after[0].StepInstances[0].Approvers) != 1 {
				t.Fatalf("wrong successor: %+v", after)
			}
			e.move(t, tc.from, 409, "approval_must_decide")
			after = after[1:]
		}
		if len(after) != len(h) || after[0].ID != h[0].ID || after[0].Status != tc.outcome {
			t.Fatalf("decision history: %+v", after)
		}
	}
	if current, _ := e.getAvailableTransitions(t); current != "Open" {
		t.Fatalf("formal rejection left item in %s", current)
	}
}

func TestApprovalSavedReviewerField(t *testing.T) {
	for _, tc := range []struct {
		name, fieldType string
		value           func(int, int) any
		eligible        bool
	}{
		{"picker", "user", func(id, _ int) any { return map[string]any{"id": id, "name": "Reviewer"} }, true},
		{"numeric", "user", func(id, _ int) any { return id }, true},
		{"mixed list", "multi_user", func(id, actor int) any {
			return []any{actor, map[string]any{"id": id, "name": "Reviewer"}, id}
		}, true},
		{"self", "user", func(_, actor int) any { return map[string]any{"id": actor, "name": "Reviewer"} }, false},
		{"fractional", "user", func(id, _ int) any { return map[string]any{"id": float64(id) + 0.5} }, false},
		{"not a user field", "number", func(id, _ int) any { return id }, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := setupConditionTestData(t)
			admin := lookupAdminUser(t, e.server).ID
			reviewer, session := newApprovalInboxMember(t, e.server, e.workspaceID, "reviewer")
			field := createV2CustomField(t, e.server, "Challenger", tc.fieldType)
			e.bindApprovalWorkflow(t, false, &field, []map[string]any{scriptRule("return true;", "condition", "", 0)})
			e.request(t, "PATCH", fmt.Sprintf("/v2/items/%d", e.itemID), map[string]any{
				"custom_field_values": map[string]any{fmt.Sprint(field): tc.value(reviewer, admin)},
			}, 200, nil)
			e.move(t, e.inProgressID, 200, "")
			h := e.approvals(t)
			if len(h) != 1 || h[0].Status != "pending" || len(h[0].StepInstances) != 1 {
				t.Fatalf("expected one pending review: %+v", h)
			}
			pool := h[0].StepInstances[0].Approvers
			if !tc.eligible {
				if len(pool) != 0 {
					t.Fatalf("unexpected approvers: %+v", pool)
				}
				return
			}
			if len(pool) != 1 || pool[0].UserID == nil || *pool[0].UserID != reviewer || !pool[0].IsActive {
				t.Fatalf("want only reviewer %d, got %+v", reviewer, pool)
			}
			path := fmt.Sprintf("/v2/approvals/%d/decisions", h[0].ID)
			vote := map[string]string{"decision": "approve"}
			var denied struct{ Error struct{ Code string } }
			e.request(t, "POST", path, vote, 400, &denied)
			if denied.Error.Code != "invalid_request" {
				t.Fatalf("unexpected requester decision error: %q", denied.Error.Code)
			}
			resp := MakeAuthRequestWithToken(t, e.server, session, "POST", path, vote)
			defer resp.Body.Close()
			AssertStatusCode(t, resp, 200)
			if after := e.approvals(t); len(after) != 2 || after[1].Status != "approved" || after[0].StatusID != e.doneID {
				t.Fatalf("review did not advance: %+v", after)
			}
		})
	}
}

func TestApprovalScreenReviewerMatchesValidatorAndSuccessorNotifications(t *testing.T) {
	e := setupConditionTestData(t)
	admin := lookupAdminUser(t, e.server).ID
	reviewer, session := newApprovalInboxMember(t, e.server, e.workspaceID, "reviewer")
	observer, inbox := newApprovalInboxMember(t, e.server, e.workspaceID, "observer")
	fieldID := createV2CustomField(t, e.server, "Review owner", "user")
	key := fmt.Sprint(fieldID)
	e.bindApprovalWorkflow(t, false, &fieldID, []map[string]any{{
		"condition_type": "field_value", "mode": "validator", "error_message": "wrong reviewer",
		"config": map[string]string{"field_identifier": key, "pattern": fmt.Sprintf("^%d$", reviewer)},
	}})
	bindApprovalInbox(t, e.server, e.configSetID, observer)
	var screen struct{ ID int }
	e.request(t, "POST", "/v2/screens", map[string]string{"name": "Review owner"}, 201, &screen)
	e.request(t, "PUT", fmt.Sprintf("/v2/screens/%d/fields", screen.ID), map[string]any{"fields": []map[string]any{
		{"field_type": "custom", "field_identifier": key, "is_required": true, "field_width": "half"},
	}}, 200, nil)
	entry := e.findTransitionID(t, e.openID, e.inProgressID)
	e.request(t, "PUT", fmt.Sprintf("/v2/transitions/%d/screen", entry), map[string]int{"screen_id": screen.ID}, 200, nil)
	e.move(t, e.inProgressID, 400, "screen_required")
	submit := func(id, status int, code string) {
		t.Helper()
		var result struct{ Error struct{ Code string } }
		e.request(t, "POST", fmt.Sprintf("/v2/items/%d/transition", e.itemID), map[string]any{
			"to_status_id": e.inProgressID,
			"fields":       map[string]any{"custom_field_values": map[string]int{key: id}},
		}, status, &result)
		if result.Error.Code != code {
			t.Fatalf("reviewer %d: got %s, want %s", id, result.Error.Code, code)
		}
	}
	submit(admin, 400, "condition_blocked")
	if len(e.approvals(t)) != 0 || len(approvalInboxSources(t, e.server, inbox, e.itemID)) != 0 {
		t.Fatal("blocked review created a request or notification")
	}
	submit(reviewer, 200, "")
	check := func(count, actor, approver int) int {
		t.Helper()
		h := e.approvals(t)
		if len(h) != count || h[0].TriggeredByUserID != actor || h[0].Status != "pending" || len(h[0].StepInstances) != 1 {
			t.Fatalf("request history: %+v", h)
		}
		pool := h[0].StepInstances[0].Approvers
		if len(pool) != 1 || pool[0].UserID == nil || *pool[0].UserID != approver || !pool[0].IsActive {
			t.Fatalf("want only reviewer %d, got %+v", approver, pool)
		}
		got := approvalInboxSources(t, e.server, inbox, e.itemID)
		if got[models.EventApprovalRequested] != count || got[models.EventApprovalStepStarted] != count || got[models.EventApprovalCompleted] != count-1 {
			t.Fatalf("after %d requests: %v", count, got)
		}
		return h[0].ID
	}
	requestID := check(1, admin, reviewer)
	vote := MakeAuthRequestWithToken(t, e.server, session, "POST", fmt.Sprintf("/v2/approvals/%d/decisions", requestID), map[string]string{"decision": "approve"})
	defer vote.Body.Close()
	AssertStatusCode(t, vote, 200)
	check(2, reviewer, admin)
}

func TestApprovalShadowedFromAllDestination(t *testing.T) {
	e := setupConditionTestData(t)
	e.bindApprovalWorkflow(t, true, nil, []map[string]any{scriptRule("return true;", "condition", "", 0)})
	e.move(t, e.inProgressID, 200, "")
	current, opts := e.getAvailableTransitions(t)
	if current != "In Progress" || len(opts) != 1 || !hasTransitionToStatus(opts, e.inProgressID) {
		t.Errorf("pending approval exposed decision destinations: %+v", opts)
	}
	e.move(t, e.doneID, 409, "approval_must_decide")
}

func TestApprovalAutomationRespectsPendingDecision(t *testing.T) {
	e := setupConditionTestData(t)
	e.bindApprovalWorkflow(t, false, nil, []map[string]any{scriptRule("return false;", "condition", "manual entry blocked", 0)})
	e.move(t, e.inProgressID, 400, "condition_blocked")
	id := createTestAction(t, e.server, fmt.Sprint(e.workspaceID), map[string]any{
		"name": "Automatic review", "trigger_type": "manual",
		"nodes": []map[string]any{
			{"id": -1, "node_type": "trigger", "node_config": "{}"},
			{"id": -2, "node_type": "condition", "node_config": `{"field_name":"title","operator":"is_not_empty","value":""}`},
			{"id": -3, "node_type": "set_status", "node_config": fmt.Sprintf(`{"status_id":%d}`, e.inProgressID)},
			{"id": -4, "node_type": "transition_item", "node_config": fmt.Sprintf(`{"target":{"mode":"explicit","status_id":%d}}`, e.doneID)},
		},
		"edges": []map[string]any{
			{"source_node_id": -1, "target_node_id": -2, "edge_type": "default"},
			{"source_node_id": -2, "target_node_id": -3, "edge_type": "true"},
			{"source_node_id": -3, "target_node_id": -4, "edge_type": "default"},
		},
	})
	path := fmt.Sprintf("/v2/workspaces/%d/actions/%d", e.workspaceID, id)
	e.request(t, http.MethodPost, path+"/execute", map[string]int{"item_id": e.itemID}, 200, nil)
	var logs []models.ActionExecutionLog
	e.request(t, "GET", path+"/logs", nil, 200, &logs)
	var trace []models.StepResult
	if len(logs) != 1 || json.Unmarshal([]byte(logs[0].ExecutionTrace), &trace) != nil || len(trace) != 3 || trace[0].Output["condition_result"] != true || trace[2].Output["skipped"] != true || trace[2].Output["rejection_code"] != "approval_must_decide" {
		t.Fatalf("automation log: %+v", logs)
	}
	if h := e.approvals(t); len(h) != 1 || h[0].Status != "pending" || h[0].StatusID != e.inProgressID {
		t.Fatalf("approval after automation: %+v", h)
	}
	if current, _ := e.getAvailableTransitions(t); current != "In Progress" {
		t.Fatalf("automation moved item to %s", current)
	}
}

func TestConditionPriorityNameAndID(t *testing.T) {
	e := setupConditionTestData(t)
	var priorities []models.Priority
	e.request(t, "GET", "/v2/priorities", nil, 200, &priorities)
	var id int
	for _, p := range priorities {
		if p.Name == "High" {
			id = p.ID
		}
	}
	if id == 0 {
		t.Fatal("High priority not found")
	}
	var rules []map[string]any
	for i, tc := range [][2]string{{"priority", "^High$"}, {"priority_id", fmt.Sprintf("^%d$", id)}} {
		rules = append(rules, map[string]any{"condition_type": "field_value", "mode": "condition", "display_order": i, "config": map[string]any{"field_identifier": tc[0], "pattern": tc[1]}, "error_message": "wrong " + tc[0]})
	}
	e.associateConditionSet(t, e.createConditionSetWithRules(t, "Match priority", e.findTransitionID(t, e.openID, e.inProgressID), "and", rules))
	e.move(t, e.inProgressID, 400, "condition_blocked")
	e.request(t, "PATCH", fmt.Sprintf("/v2/items/%d", e.itemID), map[string]int{"priority_id": id}, 200, nil)
	if _, opts := e.getAvailableTransitions(t); !hasTransitionToStatus(opts, e.inProgressID) {
		t.Errorf("matching priority hidden: %+v", opts)
	}
	e.move(t, e.inProgressID, 200, "")
}
