package tests

import (
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"

	"windshift/internal/models"
)

func TestWorkspaceHTTPCapabilities(t *testing.T) {
	t.Parallel()
	s, _ := StartTestServer(t, GetDBType())
	CreateBearerToken(t, s)
	a, _ := CreateTestWorkspace(t, s, "HTTP A", shortKey("HCA"))
	b, _ := CreateTestWorkspace(t, s, "HTTP B", shortKey("HCB"))
	session := func(name, role string) string {
		id, username, password := CreateTestUserWithCredentials(t, s, name, name+"@example.test")
		AssignWorkspaceRole(t, s, id, a, role)
		AssignWorkspaceRole(t, s, id, b, role)
		cookie, _ := CreateAuthCredentialsForUser(t, s, username, password)
		return cookie
	}
	manager, editor := session("httpmanager", "Administrator"), session("httpeditor", "Editor")
	call := func(cookie, method, path string, input any, status int, output any) {
		t.Helper()
		r := makeSessionRequest(t, method, s.APIBase+path, cookie, input, canonicalJSONHeaders(method, path))
		defer r.Body.Close()
		AssertStatusCode(t, r, status)
		if output != nil {
			DecodeJSON(t, r, output)
		}
	}
	credentials := fmt.Sprintf("/workspaces/%d/action-credentials", a)
	base := fmt.Sprintf("/v2/workspaces/%d/http-capabilities", a)
	other := fmt.Sprintf("/v2/workspaces/%d/http-capabilities", b)
	var cred, global models.ActionCredentialSanitized
	secret := map[string]any{"name": "Shared by two clients", "credential_type": "bearer_token", "secret": "test-workspace-token"}
	call(manager, "POST", credentials, secret, 201, &cred)
	call(s.SessionCookie, "POST", "/admin/action-credentials", secret, 201, &global)
	input := func(id int, host string) map[string]any {
		return map[string]any{"name": host, "is_enabled": true, "config": models.HTTPClientConfig{
			AllowedURLPatterns: []string{"https://" + host + "/**"},
			Auth:               &models.HTTPAuthRef{HeaderName: "Authorization", CredentialID: id},
		}}
	}
	first := input(cred.ID, "issues.example.com")
	var x, y models.ActionCapability
	call(manager, "POST", base, first, 201, &x)
	call(manager, "POST", base, input(cred.ID, "users.example.com"), 201, &y)
	if x.ID == y.ID || x.ID == 0 || y.ID == 0 || x.AppliesToAllWorkspaces || x.CapabilityType != "http_client" {
		t.Fatalf("expected distinct scoped HTTP clients: %+v %+v", x, y)
	}
	item := fmt.Sprintf("/%d", x.ID)
	var detail models.ActionCapability
	call(manager, "GET", base+item, nil, 200, &detail)
	if detail.ID != x.ID || detail.Config != x.Config || detail.OwnerWorkspaceID == nil || *detail.OwnerWorkspaceID != a {
		t.Fatalf("wrong persisted client: %+v", detail)
	}
	call(editor, "GET", base, nil, 404, nil)
	call(editor, "GET", base+item, nil, 404, nil)
	call(editor, "POST", base, first, 404, nil)
	call(editor, "PUT", base+item, first, 404, nil)
	call(editor, "DELETE", base+item, nil, 404, nil)
	call(manager, "POST", other, first, 400, nil)
	call(manager, "GET", other+item, nil, 404, nil)
	call(manager, "PUT", other+item, first, 404, nil)
	call(manager, "DELETE", other+item, nil, 404, nil)
	call(manager, "POST", base, input(global.ID, "issues.example.com"), 400, nil)
	var legacy models.ActionCredentialSanitized
	call(s.SessionCookie, "POST", "/admin/action-credentials", map[string]any{
		"name": "Assigned by admin", "credential_type": "bearer_token", "secret": "test-original-token",
		"applies_to_all_workspaces": false, "workspace_ids": []int{a},
	}, 201, &legacy)
	assigned := input(legacy.ID, "legacy.example.com")
	call(manager, "POST", base, assigned, 400, nil)
	call(manager, "POST", fmt.Sprintf("%s/%d/rotate", credentials, legacy.ID), map[string]any{"secret": "workspace-replacement"}, 200, &legacy)
	if legacy.OwnerWorkspaceID == nil || *legacy.OwnerWorkspaceID != a {
		t.Fatal("workspace rotation did not establish ownership")
	}
	call(manager, "POST", base, assigned, 201, nil)
	additional := input(cred.ID, "issues.example.com")
	config := additional["config"].(models.HTTPClientConfig)
	config.SecretHeaderRefs = map[string]int{"X-API-Key": global.ID}
	additional["config"] = config
	call(manager, "POST", base, additional, 400, nil)
	config.SecretHeaderRefs["X-API-Key"] = cred.ID
	call(manager, "PUT", base+item, additional, 200, nil)
	call(manager, "POST", base, input(cred.ID, "*.example.com"), 400, nil)
	call(manager, "POST", base, input(cred.ID, "127.0.0.1"), 400, nil)
	bad := input(cred.ID, "issues.example.com")
	bad["applies_to_all_workspaces"] = true
	call(manager, "POST", base, bad, 400, nil)
	var inherited models.ActionCapability
	call(s.SessionCookie, "POST", "/admin/action-capabilities", map[string]any{
		"name": "Managed", "capability_type": "http_client", "applies_to_all_workspaces": false, "workspace_ids": []int{a},
		"config": fmt.Sprintf(`{"allowed_url_patterns":["https://admin.example.com/**"],"auth":{"header_name":"Authorization","credential_id":%d}}`, global.ID),
	}, 201, &inherited)
	adminItem := fmt.Sprintf("/%d", inherited.ID)
	call(manager, "GET", base+adminItem, nil, 404, nil)
	call(manager, "PUT", base+adminItem, first, 404, nil)
	call(manager, "DELETE", base+adminItem, nil, 404, nil)
	call(s.SessionCookie, "PUT", "/admin/action-capabilities"+item, map[string]any{"applies_to_all_workspaces": true}, 400, nil)
	additional["is_enabled"] = false
	call(manager, "PUT", base+item, additional, 200, &x)
	var all []models.ActionCapability
	call(manager, "GET", base, nil, 200, &all)
	has := func(list []models.ActionCapability, id int) bool {
		return slices.ContainsFunc(list, func(c models.ActionCapability) bool { return c.ID == id })
	}
	if !has(all, x.ID) || !has(all, y.ID) || !has(all, inherited.ID) || x.IsEnabled {
		t.Fatalf("management list must include disabled client and inherited summary: %+v", all)
	}
	for _, c := range all {
		if c.ID == inherited.ID && strings.Contains(c.Config, "credential_id") {
			t.Fatal("inherited credential reference disclosed")
		}
	}
	var picker []models.ActionCapability
	call(manager, "GET", fmt.Sprintf("/workspaces/%d/action-capabilities?type=http_client", a), nil, 200, &picker)
	if has(picker, x.ID) || !has(picker, y.ID) || !has(picker, inherited.ID) {
		t.Fatalf("expected only enabled clients: %+v", picker)
	}
	var usage []models.ActionCredentialSanitized
	call(manager, "GET", credentials, nil, 200, &usage)
	idx := slices.IndexFunc(usage, func(c models.ActionCredentialSanitized) bool { return c.ID == cred.ID })
	if idx < 0 || !slices.Equal(usage[idx].UsedBy, []string{"issues.example.com", "users.example.com"}) {
		t.Fatal("both clients must appear in credential usage, including the disabled client")
	}
	call(manager, "DELETE", base+item, nil, http.StatusNoContent, nil)
	call(manager, "DELETE", base+item, nil, 404, nil)
	credItem := fmt.Sprintf("/%d", cred.ID)
	call(s.SessionCookie, "PUT", "/admin/action-credentials"+credItem, map[string]any{"applies_to_all_workspaces": true}, 400, nil)
	call(manager, "PUT", credentials+credItem, map[string]any{"is_enabled": false}, 200, nil)
	call(manager, "POST", base, first, 400, nil)
	call(s.SessionCookie, "DELETE", "/admin/action-capabilities"+adminItem, nil, 204, nil)
	call(s.SessionCookie, "DELETE", fmt.Sprintf("/admin/action-credentials/%d", global.ID), nil, 204, nil)
}
