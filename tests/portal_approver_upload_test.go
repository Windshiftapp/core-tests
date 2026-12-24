package tests

import (
	"fmt"
	"net/http"
	"testing"
	"time"
)

// WI-2332: the request viewer capability is named. The creator, external
// participants and qualifying organisation peers may engage (read, comment,
// upload); an active approver may read and comment but not upload.
func TestPortalApproverCannotUploadAttachments(t *testing.T) {
	server, _ := StartTestServer(t, GetDBType())
	CreateBearerToken(t, server)

	workspace, _ := CreateTestWorkspace(t, server, "Approver upload", shortKey("APU"))
	slug, channelID := SetupPortalChannel(t, server, workspace)
	_, ownerCookie := CreatePortalCustomerWithSession(t, server, channelID, "Approver Upload Owner", fmt.Sprintf("apu-owner-%d@example.test", time.Now().UnixNano()))
	approverID := adminUserID(t, server)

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
	review := create("/v2/statuses", map[string]any{"name": "Approver upload review", "category_id": categories.Data[0].ID})
	approved := create("/v2/statuses", map[string]any{"name": "Approver upload approved", "category_id": categories.Data[0].ID})
	rejected := create("/v2/statuses", map[string]any{"name": "Approver upload rejected", "category_id": categories.Data[0].ID})
	workflow := create("/v2/workflows", map[string]any{"name": "Approver upload workflow"})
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
	approvalSet := create("/v2/approval-sets", map[string]any{"name": "Approver upload set", "workflow_id": workflow, "set_statuses": []map[string]any{{
		"status_id": review, "approve_transition_id": approveTransition, "deny_transition_id": denyTransition, "step_mode": "sequential",
		"steps": []map[string]any{{"display_order": 0, "name": "Admin decision", "quorum_mode": "any", "approver_source": "user", "approver_user_id": approverID, "allow_self_approval": true, "on_leave_strategy": "keep"}},
	}}})
	create("/configuration-sets", map[string]any{"name": "Approver upload configuration", "workflow_id": workflow, "approval_set_id": approvalSet, "workspace_ids": []int{workspace}})

	itemID := SubmitPortalRequest(t, server, slug, ownerCookie, "Approver upload request")
	response = MakeAuthRequest(t, server, http.MethodPost, fmt.Sprintf("/v2/items/%d/transition", itemID), map[string]any{"to_status_id": review})
	AssertStatusCode(t, response, http.StatusOK)
	response.Body.Close()

	detailPath := fmt.Sprintf("/portal/%s/requests/%d", slug, itemID)
	uploadPath := detailPath + "/attachments"

	// The assigned approver can read and comment...
	read := makeSessionRequest(t, http.MethodGet, server.BaseURL+"/api"+detailPath, server.SessionCookie, nil, nil)
	defer read.Body.Close()
	AssertStatusCode(t, read, http.StatusOK)

	comment := makeSessionRequest(t, http.MethodPost, server.BaseURL+"/api"+detailPath+"/comments", server.SessionCookie, map[string]any{"content": "approver note"}, nil)
	defer comment.Body.Close()
	AssertStatusCode(t, comment, http.StatusCreated)

	// ...but not upload: uploads are for engaged participants, not approvers.
	denied := makePortalMultipartRequest(t, server, server.SessionCookie, uploadPath, "approver.png", validTestPNG(t))
	defer denied.Body.Close()
	AssertStatusCode(t, denied, http.StatusNotFound)

	// The creator remains able to upload on the same request.
	allowed := makePortalMultipartRequest(t, server, ownerCookie, uploadPath, "owner.png", validTestPNG(t))
	defer allowed.Body.Close()
	AssertStatusCode(t, allowed, http.StatusCreated)
}
