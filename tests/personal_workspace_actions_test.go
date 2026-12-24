package tests

import (
	"fmt"
	"net/http"
	"slices"
	"testing"

	"windshift/internal/models"
)

func TestPersonalWorkspaceActionEndpoints(t *testing.T) {
	server, _ := StartTestServer(t, GetDBType())
	CreateBearerToken(t, server)
	ownerID, username, password := CreateTestUserWithCredentials(t, server, "personal-owner", "personal-owner@example.test")
	owner, ownerToken := CreateAuthCredentialsForUser(t, server, username, password)
	_, username, password = CreateTestUserWithCredentials(t, server, "other-owner", "other-owner@example.test")
	other, otherToken := CreateAuthCredentialsForUser(t, server, username, password)

	resp := MakeAuthRequestWithToken(t, server, owner, http.MethodGet, "/workspaces/personal", nil)
	defer resp.Body.Close()
	AssertStatusCode(t, resp, http.StatusCreated)
	var workspace models.Workspace
	DecodeJSON(t, resp, &workspace)
	path := fmt.Sprintf("/workspaces/%d", workspace.ID)
	created := MakeBearerRequestWithToken(t, server, ownerToken, http.MethodPost, "/rest/api/v2/items",
		map[string]any{"workspace_id": workspace.ID, "title": "Personal task", "is_task": true})
	defer created.Body.Close()
	AssertStatusCode(t, created, http.StatusCreated)
	var task models.Item
	DecodeJSON(t, created, &task)

	profile := MakeAuthRequestWithToken(t, server, owner, http.MethodGet, fmt.Sprintf("/users/%d/permissions", ownerID), nil)
	defer profile.Body.Close()
	AssertStatusCode(t, profile, http.StatusOK)
	var permissions models.UserPermissionSummary
	DecodeJSON(t, profile, &permissions)
	keys := permissions.WorkspacePermissions[workspace.ID]
	if !slices.Contains(keys, models.PermissionItemEdit) {
		t.Fatalf("personal owner permissions = %v", keys)
	}
	for _, key := range []string{models.PermissionActionManage, models.PermissionActionCredentialManage, models.PermissionActionSetActor} {
		if slices.Contains(keys, key) {
			t.Errorf("unexpected personal permission %s", key)
		}
	}

	// Use a real action from a regular workspace for cross-workspace requests.
	regularID, regularKey := CreateTestWorkspace(t, server, "Action control", shortKey("ACT"))
	regularPath := fmt.Sprintf("/workspaces/%d", regularID)
	definition := makeSimpleSetFieldAction("Manual", "manual", "description", "changed")
	actionID := createTestAction(t, server, fmt.Sprint(regularID), definition)
	action := fmt.Sprintf("/actions/%d", actionID)
	for _, actor := range []struct{ name, cookie, bearer string }{
		{"owner", owner, ownerToken}, {"other", other, otherToken}, {"admin", server.SessionCookie, server.BearerToken},
	} {
		t.Run(actor.name, func(t *testing.T) {
			credentials := makeSessionRequest(t, http.MethodGet, server.APIBase+path+"/action-credentials", actor.cookie, nil, nil)
			defer credentials.Body.Close()
			AssertStatusCode(t, credentials, http.StatusNotFound)
			for _, tc := range []struct {
				method, suffix string
				body           any
				v1             bool
			}{
				{http.MethodGet, "/actions", nil, true},
				{http.MethodGet, "/http-capabilities", nil, false},
				{http.MethodPost, "/actions", definition, true},
				{http.MethodPost, "/actions/validate", definition, true},
				{http.MethodGet, "/action-catalog", nil, true},
				{http.MethodPost, "/action-templates/close_subtasks_on_parent_close/apply", nil, false},
				{http.MethodGet, action, nil, true},
				{http.MethodPatch, action, definition, true},
				{http.MethodDelete, action, nil, true},
				{http.MethodPost, action + "/execute", map[string]int{"item_id": task.ID}, false},
				{http.MethodGet, action + "/logs", nil, false},
				{http.MethodGet, action + "/revisions", nil, false},
				{http.MethodGet, action + "/revisions/1", nil, false},
			} {
				t.Run(tc.method+tc.suffix, func(t *testing.T) {
					endpoint := path + tc.suffix
					session := makeSessionRequest(t, tc.method, server.APIBase+"/v2"+endpoint, actor.cookie, tc.body, canonicalJSONHeaders(tc.method, "/v2"+endpoint))
					defer session.Body.Close()
					AssertStatusCode(t, session, http.StatusNotFound)
					bearer := MakeBearerRequestWithToken(t, server, actor.bearer, tc.method, "/rest/api/v2"+endpoint, tc.body)
					defer bearer.Body.Close()
					AssertStatusCode(t, bearer, http.StatusNotFound)
					if tc.v1 {
						method := tc.method
						if method == http.MethodPatch {
							method = http.MethodPut
						}
						legacy := MakeBearerRequestWithToken(t, server, actor.bearer, method, "/rest/api/v1"+endpoint, tc.body)
						defer legacy.Body.Close()
						AssertStatusCode(t, legacy, http.StatusNotFound)
					}
				})
			}
			for _, suffix := range []string{"/action-logs", "/action-capabilities"} {
				t.Run("GET"+suffix, func(t *testing.T) {
					response := makeSessionRequest(t, http.MethodGet, server.APIBase+path+suffix, actor.cookie, nil, nil)
					defer response.Body.Close()
					AssertStatusCode(t, response, http.StatusForbidden)
				})
			}
		})
	}

	db := server.server.DB()
	var count int
	if err := db.QueryRow(`SELECT COUNT(*) FROM actions WHERE workspace_id = ?`, workspace.ID).Scan(&count); err != nil || count != 0 {
		t.Fatalf("personal actions = %d, err = %v", count, err)
	}
	if err := db.QueryRow(`SELECT COUNT(*) FROM action_execution_logs WHERE action_id = ?`, actionID).Scan(&count); err != nil || count != 0 {
		t.Fatalf("cross-workspace executions = %d, err = %v", count, err)
	}
	regularItem := CreateTestItem(t, server, regularID, "Regular item")
	credentials := MakeAuthRequest(t, server, http.MethodGet, regularPath+"/action-credentials", nil)
	defer credentials.Body.Close()
	AssertStatusCode(t, credentials, http.StatusOK)
	executed := MakeBearerRequest(t, server, http.MethodPost, "/rest/api/v2"+regularPath+action+"/execute", map[string]int{"item_id": regularItem})
	defer executed.Body.Close()
	AssertStatusCode(t, executed, http.StatusOK)
	if got := getItem(t, server, regularItem)["description"]; got != "changed" {
		t.Errorf("regular item description = %v", got)
	}
	denied := makeSessionRequest(t, http.MethodGet, server.APIBase+"/workspaces/"+workspace.Key+"/action-logs", server.SessionCookie, nil, nil)
	defer denied.Body.Close()
	AssertStatusCode(t, denied, http.StatusForbidden)
	logs := makeSessionRequest(t, http.MethodGet, server.APIBase+"/workspaces/"+regularKey+"/action-logs", server.SessionCookie, nil, nil)
	defer logs.Body.Close()
	AssertStatusCode(t, logs, http.StatusOK)

	edit := MakeBearerRequestWithToken(t, server, ownerToken, http.MethodPatch, fmt.Sprintf("/rest/api/v2/items/%d", task.ID), map[string]string{"title": "Edited task"})
	defer edit.Body.Close()
	AssertStatusCode(t, edit, http.StatusOK)
	DecodeJSON(t, edit, &task)
	if task.Title != "Edited task" {
		t.Fatalf("personal task title = %q", task.Title)
	}
	detail := MakeAuthRequestWithToken(t, server, owner, http.MethodGet, fmt.Sprintf("/items/%d/detail-summary", task.ID), nil)
	defer detail.Body.Close()
	AssertStatusCode(t, detail, http.StatusOK)
	var summary struct {
		ManualActions []any `json:"manual_actions"`
	}
	DecodeJSON(t, detail, &summary)
	if summary.ManualActions == nil || len(summary.ManualActions) != 0 {
		t.Fatalf("manual_actions = %#v, want []", summary.ManualActions)
	}
}
