package tests

import (
	"fmt"
	"net/http"
	"testing"
)

func TestIssueSyncItemsWorkspaceBoundary(t *testing.T) {
	t.Parallel()
	// The shared server's built-in Viewer role can be renamed by other tests.
	server, cleanup := StartIsolatedTestServer(t, GetDBType())
	defer cleanup()
	CreateBearerToken(t, server)
	local, _ := CreateTestWorkspace(t, server, "Sync viewer", shortKey("ISV"))
	other, _ := CreateTestWorkspace(t, server, "Other sync", shortKey("ISO"))
	LockDownWorkspace(t, server, local)
	LockDownWorkspace(t, server, other)
	user, name, pass := CreateTestUserWithCredentials(t, server, "sync_viewer", "sync-viewer@test.com")
	AssignWorkspaceRole(t, server, user, local, "Viewer")
	token := CreateBearerTokenForUser(t, server, name, pass)
	path := fmt.Sprintf("/workspaces/%d/issue-sync/preflight", local)
	probe := MakeAuthRequestWithToken(t, server, token, http.MethodPost, path, map[string]int{"workspace_repository_id": 1})
	defer probe.Body.Close()
	AssertStatusCode(t, probe, http.StatusForbidden)
	for _, tc := range []struct{ workspace, status int }{{local, http.StatusOK}, {other, http.StatusForbidden}} {
		path := fmt.Sprintf("/workspaces/%d/issue-sync/items?page=1&page_size=25", tc.workspace)
		resp := MakeAuthRequestWithToken(t, server, token, http.MethodGet, path, nil)
		defer resp.Body.Close()
		AssertStatusCode(t, resp, tc.status)
		if tc.status == http.StatusOK && resp.Header.Get("X-Total-Count") != "0" {
			t.Errorf("unconfigured workspace: expected zero total, got %q", resp.Header.Get("X-Total-Count"))
		}
	}
}
