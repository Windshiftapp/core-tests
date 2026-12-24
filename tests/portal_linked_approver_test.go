package tests

import (
	"fmt"
	"net/http"
	"testing"
)

// WI-2333: an internal user assigned to an approval only through a linked
// portal-customer identity must be able to open the related item context, not
// just see the approval in the list. The list, related context and decision
// handlers must resolve the same approval actor.
func TestPortalLinkedCustomerApproverCanOpenRelatedItem(t *testing.T) {
	server, _ := StartTestServer(t, GetDBType())
	CreateBearerToken(t, server)

	workspace, _ := CreateTestWorkspace(t, server, "Linked approver", shortKey("LAP"))
	slug, channelID := SetupPortalChannel(t, server, workspace)
	customerID, customerCookie := CreatePortalCustomerWithSession(t, server, channelID, "Linked Approver", "linked-approver@example.test")

	create := func(path string, input any) int {
		t.Helper()
		response := MakeAuthRequest(t, server, http.MethodPost, path, input)
		defer response.Body.Close()
		AssertStatusCode(t, response, http.StatusCreated)
		var body map[string]any
		DecodeJSON(t, response, &body)
		return ExtractIDFromResponse(t, body)
	}
	var categories struct {
		Data []struct{ ID int } `json:"data"`
	}
	response := MakeAuthRequest(t, server, http.MethodGet, "/v2/status-categories", nil)
	AssertStatusCode(t, response, http.StatusOK)
	DecodeJSON(t, response, &categories)
	response.Body.Close()
	if len(categories.Data) == 0 {
		t.Fatal("missing status category")
	}
	review := create("/v2/statuses", map[string]any{"name": "Linked review", "category_id": categories.Data[0].ID})
	approved := create("/v2/statuses", map[string]any{"name": "Linked approved", "category_id": categories.Data[0].ID})
	rejected := create("/v2/statuses", map[string]any{"name": "Linked rejected", "category_id": categories.Data[0].ID})
	workflow := create("/v2/workflows", map[string]any{"name": "Linked approval workflow"})
	response = MakeAuthRequest(t, server, http.MethodPut, fmt.Sprintf("/v2/workflows/%d/transitions", workflow), map[string]any{"transitions": []map[string]any{
		{"from_status_id": nil, "to_status_id": 1},
		{"from_status_id": 1, "to_status_id": review},
		{"from_status_id": review, "to_status_id": approved},
		{"from_status_id": review, "to_status_id": rejected},
	}})
	AssertStatusCode(t, response, http.StatusOK)
	var transitions struct {
		Data []struct {
			ID int
			To struct{ ID int }
		} `json:"data"`
	}
	DecodeJSON(t, response, &transitions)
	response.Body.Close()
	approveTransition, denyTransition := 0, 0
	for _, transition := range transitions.Data {
		if transition.To.ID == approved {
			approveTransition = transition.ID
		}
		if transition.To.ID == rejected {
			denyTransition = transition.ID
		}
	}
	approvalSet := create("/v2/approval-sets", map[string]any{"name": "Linked approval set", "workflow_id": workflow, "set_statuses": []map[string]any{{
		"status_id": review, "approve_transition_id": approveTransition, "deny_transition_id": denyTransition, "step_mode": "sequential",
		"steps": []map[string]any{{"display_order": 0, "name": "Creator decision", "quorum_mode": "any", "approver_source": "creator", "allow_self_approval": true, "on_leave_strategy": "keep"}},
	}}})
	create("/configuration-sets", map[string]any{"name": "Linked configuration", "workflow_id": workflow, "approval_set_id": approvalSet, "workspace_ids": []int{workspace}})

	// The customer creates the request and the approval pool resolves to that
	// customer identity.
	itemID := SubmitPortalRequest(t, server, slug, customerCookie, "Linked approver request")
	response = MakeAuthRequest(t, server, http.MethodPost, fmt.Sprintf("/v2/items/%d/transition", itemID), map[string]any{"to_status_id": review})
	AssertStatusCode(t, response, http.StatusOK)
	response.Body.Close()

	// An internal user linked to that customer is now the effective approver.
	admin := lookupAdminUser(t, server)
	if _, err := server.DB().ExecWrite(`UPDATE portal_customers SET user_id = ? WHERE id = ?`, admin.ID, customerID); err != nil {
		t.Fatalf("link portal customer: %v", err)
	}

	detail := makeSessionRequest(t, http.MethodGet, server.BaseURL+"/api/portal/"+slug+fmt.Sprintf("/requests/%d", itemID), server.SessionCookie, nil, nil)
	defer detail.Body.Close()
	AssertStatusCode(t, detail, http.StatusOK)

	timeline := MakeAuthRequest(t, server, http.MethodGet, fmt.Sprintf("/v2/items/%d/approvals", itemID), nil)
	AssertStatusCode(t, timeline, http.StatusOK)
	var timelineBody struct {
		Data []struct{ ID int } `json:"data"`
	}
	DecodeJSON(t, timeline, &timelineBody)
	timeline.Body.Close()
	if len(timelineBody.Data) != 1 {
		t.Fatalf("approval timeline = %+v, want one pending approval", timelineBody)
	}
	approvalID := timelineBody.Data[0].ID

	// The detail projects the effective decision capability so the UI can
	// render the controls for a linked-customer approver (WI-2333).
	detailApproval := makeSessionRequest(t, http.MethodGet, server.BaseURL+"/api/portal/"+slug+fmt.Sprintf("/approvals/%d", approvalID), server.SessionCookie, nil, nil)
	defer detailApproval.Body.Close()
	AssertStatusCode(t, detailApproval, http.StatusOK)
	var approvalDetail struct {
		CanDecide bool `json:"can_decide"`
	}
	DecodeJSON(t, detailApproval, &approvalDetail)
	if !approvalDetail.CanDecide {
		t.Fatal("linked-customer approver must be told it can decide")
	}

	decide := makeSessionRequest(t, http.MethodPost, server.BaseURL+"/api/portal/"+slug+fmt.Sprintf("/approvals/%d/decide", approvalID), server.SessionCookie, map[string]any{"decision": "approve"}, nil)
	defer decide.Body.Close()
	AssertStatusCode(t, decide, http.StatusOK)

	// A historical approver keeps read access but must not be told it can
	// decide again.
	historical := makeSessionRequest(t, http.MethodGet, server.BaseURL+"/api/portal/"+slug+fmt.Sprintf("/approvals/%d", approvalID), server.SessionCookie, nil, nil)
	defer historical.Body.Close()
	AssertStatusCode(t, historical, http.StatusOK)
	var historicalDetail struct {
		CanDecide bool `json:"can_decide"`
	}
	DecodeJSON(t, historical, &historicalDetail)
	if historicalDetail.CanDecide {
		t.Fatal("historical approver must not be told it can decide")
	}
}
