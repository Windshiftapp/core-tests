package tests

import (
	"fmt"
	"net/http"
	"testing"
)

type draftAccessResponse struct {
	draftResponse
	ProjectName        string `json:"project_name"`
	CustomerName       string `json:"customer_name"`
	CustomerBuiltinKey string `json:"customer_builtin_key"`
	ItemTitle          string `json:"item_title"`
	WorkspaceName      string `json:"workspace_name"`
	WorkspaceKey       string `json:"workspace_key"`
}

func TestV2DraftLinkedResourceAccess(t *testing.T) {
	s, cleanup := StartTestServer(t, GetDBType())
	defer cleanup()
	CreateBearerToken(t, s)
	_, username, password := CreateTestUserWithCredentials(t, s, "draft-reader", "draft-reader@example.com")
	session, bearer := CreateAuthCredentialsForUser(t, s, username, password)

	for _, surface := range []string{"session", "bearer"} {
		t.Run(surface, func(t *testing.T) {
			request := func(t *testing.T, method, path string, body any, status int, out any) {
				t.Helper()
				var response *http.Response
				if surface == "session" {
					url := s.BaseURL + "/api/v2" + path
					response = makeSessionRequest(t, method, url, session, body, canonicalJSONHeaders(method, url))
				} else {
					response = MakeBearerRequestWithToken(t, s, bearer, method, "/rest/api/v2"+path, body)
				}
				defer response.Body.Close()
				if response.StatusCode != status {
					AssertStatusCode(t, response, status)
					t.FailNow()
				}
				if out != nil {
					DecodeJSON(t, response, out)
				}
			}
			workspaceID, _ := CreateTestWorkspace(t, s, "Draft access "+surface, "DA"+surface[:1])
			itemID := CreateTestItem(t, s, workspaceID, "Visible draft item")
			projectID := createTimeProjectFixture(t, s, "Draft access "+surface)
			projectPath := fmt.Sprintf("/time/projects/%d", projectID)
			var timer struct {
				ID int `json:"id"`
			}
			request(t, "POST", "/time/timers", map[string]any{"workspace_id": workspaceID, "item_id": itemID, "project_id": projectID}, 201, &timer)
			var stopped struct {
				DraftID int `json:"draft_id"`
			}
			request(t, "POST", "/time/timers/active/stop", map[string]any{"timer_id": timer.ID}, 200, &stopped)
			path := fmt.Sprintf("/time/worklog-drafts/%d", stopped.DraftID)
			var initial draftAccessResponse
			request(t, "GET", path, nil, 200, &initial)
			if initial.ProjectName != "Draft access "+surface || initial.CustomerName != "Draft access "+surface+" Customer" || initial.ItemTitle != "Visible draft item" || initial.WorkspaceName != "Draft access "+surface {
				t.Fatalf("authorized metadata = %+v", initial)
			}

			// Restrict the project to the administrator, then rename linked data.
			var users []struct {
				ID       int    `json:"id"`
				Username string `json:"username"`
			}
			worklogPolicyRequest(t, s, s.SessionCookie, "GET", "/users", nil, 200, &users)
			adminID := 0
			for _, user := range users {
				if user.Username == "admin" {
					adminID = user.ID
				}
			}
			if adminID == 0 {
				t.Fatal("admin user missing")
			}
			worklogPolicyRequest(t, s, s.SessionCookie, "POST", projectPath+"/members", map[string]any{"principal_type": "user", "principal_id": adminID}, 201, nil)
			LockDownWorkspace(t, s, workspaceID)
			worklogPolicyRequest(t, s, s.SessionCookie, "PATCH", projectPath, map[string]any{"name": "Secret renamed project"}, 200, nil)
			worklogPolicyRequest(t, s, s.SessionCookie, "PATCH", fmt.Sprintf("/items/%d", itemID), map[string]any{"title": "Secret renamed item"}, 200, nil)

			t.Run("reads redact after revocation", func(t *testing.T) {
				var got draftAccessResponse
				request(t, "GET", path, nil, 200, &got)
				assertDraftLabelsRedacted(t, got)
				var listed []draftAccessResponse
				request(t, "GET", "/time/worklog-drafts", nil, 200, &listed)
				found := false
				for _, draft := range listed {
					if draft.ID == initial.ID {
						found = true
						assertDraftLabelsRedacted(t, draft)
					}
				}
				if !found {
					t.Fatal("owned draft missing from list after revocation")
				}
			})
			t.Run("owned draft remains editable", func(t *testing.T) {
				var edited draftAccessResponse
				request(t, "PATCH", path, map[string]any{"version": initial.Version, "description": "Recoverable work"}, 200, &edited)
				assertDraftLabelsRedacted(t, edited)
				if edited.Description != "Recoverable work" || edited.Version != initial.Version+1 || edited.ProjectID == nil || *edited.ProjectID != projectID {
					t.Fatalf("edited draft = %+v", edited)
				}
				initial.Version = edited.Version
			})

			// Clear the revoked association so attempts to reattach it are changes.
			var cleared draftAccessResponse
			request(t, "PATCH", path, map[string]any{"version": initial.Version, "project_id": nil}, 200, &cleared)
			for _, deniedID := range []int{projectID, 2147483647} {
				t.Run(fmt.Sprintf("association %d denied", deniedID), func(t *testing.T) {
					var denial struct {
						Error struct {
							Code    string `json:"code"`
							Message string `json:"message"`
						} `json:"error"`
					}
					request(t, "PATCH", path, map[string]any{"version": cleared.Version, "project_id": deniedID}, 404, &denial)
					if denial.Error.Code != "not_found" || denial.Error.Message != "Time project was not found" {
						t.Fatalf("denial = %+v", denial)
					}
					var unchanged draftAccessResponse
					request(t, "GET", path, nil, 200, &unchanged)
					if unchanged.ProjectID != nil || unchanged.Version != cleared.Version {
						t.Fatalf("denied patch changed draft: %+v", unchanged)
					}
				})
			}
			t.Run("other owner remains hidden", func(t *testing.T) {
				otherID := stopTimerForDraft(t, s, startProjectlessTimer(t, s, workspaceID))
				for _, method := range []string{"GET", "PATCH", "DELETE", "POST"} {
					otherPath := fmt.Sprintf("/time/worklog-drafts/%d", otherID)
					if method == "POST" {
						otherPath += "/book"
					}
					var denial struct {
						Error struct {
							Code    string `json:"code"`
							Message string `json:"message"`
						} `json:"error"`
					}
					request(t, method, otherPath, map[string]any{"version": 1, "project_id": projectID}, 404, &denial)
					if denial.Error.Code != "not_found" || denial.Error.Message != "Draft was not found" {
						t.Fatalf("%s denial = %+v", method, denial)
					}
				}
				var listed []draftAccessResponse
				request(t, "GET", "/time/worklog-drafts", nil, 200, &listed)
				for _, draft := range listed {
					if draft.ID == otherID {
						t.Fatalf("another owner's draft disclosed in list: %+v", draft)
					}
				}
			})
		})
	}
}

func assertDraftLabelsRedacted(t *testing.T, draft draftAccessResponse) {
	t.Helper()
	if draft.ProjectName != "" || draft.CustomerName != "" || draft.CustomerBuiltinKey != "" || draft.ItemTitle != "" || draft.WorkspaceName != "" || draft.WorkspaceKey != "" {
		t.Errorf("inaccessible draft labels disclosed: %+v", draft)
	}
}
