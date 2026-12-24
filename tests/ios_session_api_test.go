package tests

import (
	"fmt"
	"net/http"
	"net/url"
	"testing"

	"windshift/internal/auth"
	"windshift/internal/server"
)

func TestIOSSessionAPIRespectsCSRFAndLogout(t *testing.T) {
	s, cleanup := StartTestServerWithConfig(t, GetDBType(), func(cfg *server.Config) {
		cfg.DisableCSRF = false
		cfg.AllowInsecureHTTP = true // The test client uses plain HTTP.
		cfg.WebAuthn.RPID = "localhost"
	})
	t.Cleanup(cleanup)

	nativeHeaders := map[string]string{"Sec-Fetch-Site": "none"}
	setup := makeRequest(t, http.MethodPost, s.APIBase+"/setup/complete", "", map[string]any{
		"admin_user": map[string]string{
			"email": "ios-admin@example.test", "username": "ios-admin", "password": "testpass123",
			"first_name": "iOS", "last_name": "Admin",
		},
		"module_settings": map[string]bool{"time_tracking_enabled": true},
	}, nativeHeaders)
	AssertStatusCode(t, setup, http.StatusOK)
	setup.Body.Close()

	login := makeRequest(t, http.MethodPost, s.APIBase+"/auth/login", "", map[string]string{
		"email_or_username": "ios-admin", "password": "testpass123",
	}, nativeHeaders)
	AssertStatusCode(t, login, http.StatusOK)
	for _, cookie := range login.Cookies() {
		if cookie.Name == auth.SessionCookieName {
			nativeHeaders["Cookie"] = cookie.Name + "=" + cookie.Value
			break
		}
	}
	login.Body.Close()
	if nativeHeaders["Cookie"] == "" {
		t.Fatal("login did not issue a session cookie")
	}

	me := makeRequest(t, http.MethodGet, s.APIBase+"/v2/users/me", "", nil, nativeHeaders)
	AssertStatusCode(t, me, http.StatusOK)
	var meBody struct {
		Data struct {
			ID       int    `json:"id"`
			FullName string `json:"full_name"`
		} `json:"data"`
	}
	DecodeJSON(t, me, &meBody)
	me.Body.Close()
	if meBody.Data.ID == 0 || meBody.Data.FullName != "iOS Admin" {
		t.Fatalf("current user = %+v", meBody.Data)
	}

	query := url.Values{
		"ql":               {fmt.Sprintf("assignee_id = %d", meBody.Data.ID)},
		"sub_ql":           {"status_completed = false"},
		"exclude_personal": {"true"},
		"fields":           {"summary"},
		"page":             {"1"},
		"page_size":        {"30"},
		"sort":             {"-last_active_at"},
	}
	work := makeRequest(t, http.MethodGet, s.APIBase+"/v2/items?"+query.Encode(), "", nil, nativeHeaders)
	AssertStatusCode(t, work, http.StatusOK)
	work.Body.Close()

	preferences := s.APIBase + "/v2/users/me/preferences"
	patchHeaders := map[string]string{
		"Content-Type": "application/merge-patch+json",
		"Cookie":       nativeHeaders["Cookie"],
	}
	patch := map[string]string{"color_mode": "dark"}
	denied := makeRequest(t, http.MethodPatch, preferences, "", patch, patchHeaders)
	AssertStatusCode(t, denied, http.StatusForbidden)
	denied.Body.Close()
	patchHeaders["Sec-Fetch-Site"] = "none"
	update := makeRequest(t, http.MethodPatch, preferences, "", patch, patchHeaders)
	AssertStatusCode(t, update, http.StatusOK)
	var preferenceBody struct {
		Data struct {
			ColorMode string `json:"color_mode"`
		} `json:"data"`
	}
	DecodeJSON(t, update, &preferenceBody)
	update.Body.Close()
	if preferenceBody.Data.ColorMode != "dark" {
		t.Fatalf("color mode = %q, want dark", preferenceBody.Data.ColorMode)
	}

	logout := makeRequest(t, http.MethodPost, s.APIBase+"/auth/logout", "", map[string]string{}, nativeHeaders)
	AssertStatusCode(t, logout, http.StatusOK)
	logout.Body.Close()
	expired := makeRequest(t, http.MethodGet, s.APIBase+"/v2/users/me", "", nil, nativeHeaders)
	AssertStatusCode(t, expired, http.StatusUnauthorized)
	expired.Body.Close()
}

func TestIOSAssigneeMergePatchRequiresItemEditPermission(t *testing.T) {
	s, cleanup := StartTestServer(t, GetDBType())
	t.Cleanup(cleanup)
	CreateBearerToken(t, s)
	workspaceID, _ := CreateTestWorkspace(t, s, "Mobile assignment", shortKey("IAS"))
	editorID, editorName, editorPassword := CreateTestUserWithCredentials(t, s, "ios_editor", "ios_editor@example.test")
	viewerID, viewerName, viewerPassword := CreateTestUserWithCredentials(t, s, "ios_viewer", "ios_viewer@example.test")
	AssignWorkspaceRole(t, s, editorID, workspaceID, "Editor")
	AssignWorkspaceRole(t, s, viewerID, workspaceID, "Viewer")
	editor := CreateBearerTokenForUser(t, s, editorName, editorPassword)
	viewer := CreateBearerTokenForUser(t, s, viewerName, viewerPassword)
	itemID := CreateTestItem(t, s, workspaceID, "Change assignee from iOS")
	endpoint := fmt.Sprintf("%s/v2/items/%d", s.APIBase, itemID)
	headers := map[string]string{"Content-Type": "application/merge-patch+json", "Sec-Fetch-Site": "none"}
	assign := map[string]any{"assignee_id": editorID}
	clear := map[string]any{"assignee_id": nil}
	type item struct {
		AssigneeID *int `json:"assignee_id"`
	}
	visible := makeSessionRequest(t, http.MethodGet, endpoint, viewer, nil, nil)
	AssertStatusCode(t, visible, http.StatusOK)
	visible.Body.Close()

	assigned := makeSessionRequest(t, http.MethodPatch, endpoint, editor, assign, headers)
	AssertStatusCode(t, assigned, http.StatusOK)
	var updated item
	DecodeJSON(t, assigned, &updated)
	assigned.Body.Close()
	if updated.AssigneeID == nil || *updated.AssigneeID != editorID {
		t.Fatalf("assignment was not applied: %+v", updated)
	}

	denied := makeSessionRequest(t, http.MethodPatch, endpoint, viewer, clear, headers)
	lifecycleAPIError(t, denied, http.StatusNotFound, "not_found", "Item not found")
	unchanged := makeSessionRequest(t, http.MethodGet, endpoint, editor, nil, nil)
	AssertStatusCode(t, unchanged, http.StatusOK)
	updated = item{}
	DecodeJSON(t, unchanged, &updated)
	unchanged.Body.Close()
	if updated.AssigneeID == nil || *updated.AssigneeID != editorID {
		t.Fatalf("denied update changed assignment: %+v", updated)
	}

	unassigned := makeSessionRequest(t, http.MethodPatch, endpoint, editor, clear, headers)
	AssertStatusCode(t, unassigned, http.StatusOK)
	updated = item{}
	DecodeJSON(t, unassigned, &updated)
	unassigned.Body.Close()
	if updated.AssigneeID != nil {
		t.Fatalf("assignment was not cleared: %+v", updated)
	}
}
