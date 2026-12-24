package tests

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
)

func TestV2WorkspaceAgentPRTrigger(t *testing.T) {
	server, cleanup := StartIsolatedTestServer(t, GetDBType())
	defer cleanup()
	CreateBearerToken(t, server)
	id, _ := CreateTestWorkspace(t, server, "PR commands", shortKey("PRC"))
	other, _ := CreateTestWorkspace(t, server, "Other workspace", shortKey("PRO"))
	path := fmt.Sprintf("/v2/workspaces/%d", id)
	check := func(workspaceID int, want string) {
		t.Helper()
		resp := MakeAuthRequest(t, server, http.MethodGet, fmt.Sprintf("/v2/workspaces/%d", workspaceID), nil)
		defer resp.Body.Close()
		AssertStatusCode(t, resp, http.StatusOK)
		var workspace struct {
			Token string `json:"agent_pr_trigger_token"`
		}
		DecodeJSON(t, resp, &workspace)
		if workspace.Token != want {
			t.Fatalf("workspace %d command = %q, want %q", workspaceID, workspace.Token, want)
		}
	}
	patch := func(token any, status int) {
		t.Helper()
		resp := MakeAuthRequest(t, server, http.MethodPatch, path, map[string]any{"agent_pr_trigger_token": token})
		defer resp.Body.Close()
		AssertStatusCode(t, resp, status)
	}
	check(id, "/agent")
	patch("/ws-fix", http.StatusOK)
	check(id, "/ws-fix")
	check(other, "/agent")
	for _, invalid := range []any{nil, "", "/", "please", "/two words", "/.*", "/" + strings.Repeat("a", 33)} {
		patch(invalid, http.StatusBadRequest)
	}
	editor, name, password := CreateTestUserWithCredentials(t, server, "pr_editor", "pr_editor@test.com")
	AssignWorkspaceRole(t, server, editor, id, "Editor")
	AssignWorkspaceRole(t, server, editor, other, "Administrator")
	cookie, _ := CreateAuthCredentialsForUser(t, server, name, password)
	allowed := MakeAuthRequestWithToken(t, server, cookie, http.MethodPatch, fmt.Sprintf("/v2/workspaces/%d", other), map[string]any{"agent_pr_trigger_token": "/other"})
	defer allowed.Body.Close()
	AssertStatusCode(t, allowed, http.StatusOK)
	var updated struct {
		Token string `json:"agent_pr_trigger_token"`
	}
	DecodeJSON(t, allowed, &updated)
	if updated.Token != "/other" {
		t.Fatalf("PATCH returned %q, want /other", updated.Token)
	}
	denied := MakeAuthRequestWithToken(t, server, cookie, http.MethodPatch, path, map[string]any{"agent_pr_trigger_token": "/other"})
	defer denied.Body.Close()
	AssertStatusCode(t, denied, http.StatusNotFound)
	check(id, "/ws-fix")
	patch("@agent", http.StatusOK)
	check(id, "@agent")
}
