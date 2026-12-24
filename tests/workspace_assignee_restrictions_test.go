package tests

import (
	"fmt"
	"net/http"
	"testing"
)

// WI-2526: the strict assignee switch is a workspace setting that limits the
// assignee roster to explicit Editor and Administrator members. It must
// round-trip through the v2 workspace API and change what the picker roster
// returns, and only a workspace admin may flip it.
func TestV2WorkspaceAssigneeRestrictionRoundTrip(t *testing.T) {
	server, cleanup := StartIsolatedTestServer(t, GetDBType())
	defer cleanup()
	CreateBearerToken(t, server)

	workspaceID, _ := CreateTestWorkspace(t, server, "Assignee restriction", shortKey("ASR"))
	editorID, _, _ := CreateTestUserWithCredentials(t, server, "asr_editor", "asr_editor@test.com")
	administratorID, _, _ := CreateTestUserWithCredentials(t, server, "asr_workspace_admin", "asr_workspace_admin@test.com")
	viewerID, viewerName, viewerPassword := CreateTestUserWithCredentials(t, server, "asr_viewer", "asr_viewer@test.com")
	AssignWorkspaceRole(t, server, editorID, workspaceID, "Editor")
	AssignWorkspaceRole(t, server, administratorID, workspaceID, "Administrator")
	AssignWorkspaceRole(t, server, viewerID, workspaceID, "Viewer")

	assignableIDs := func() map[int]bool {
		t.Helper()
		resp := MakeAuthRequest(t, server, http.MethodGet,
			fmt.Sprintf("/v2/workspaces/%d/assignable-users", workspaceID), nil)
		defer resp.Body.Close()
		AssertStatusCode(t, resp, http.StatusOK)
		var users []surfaceDirectoryUser
		DecodeJSON(t, resp, &users)
		ids := make(map[int]bool, len(users))
		for _, user := range users {
			ids[user.ID] = true
		}
		return ids
	}

	readFlag := func() bool {
		t.Helper()
		resp := MakeAuthRequest(t, server, http.MethodGet,
			fmt.Sprintf("/v2/workspaces/%d", workspaceID), nil)
		defer resp.Body.Close()
		AssertStatusCode(t, resp, http.StatusOK)
		var workspace struct {
			RestrictAssigneesToMembers bool `json:"restrict_assignees_to_members"`
		}
		DecodeJSON(t, resp, &workspace)
		return workspace.RestrictAssigneesToMembers
	}

	if readFlag() {
		t.Fatal("restrict_assignees_to_members defaults to true, want false")
	}
	before := assignableIDs()
	if !before[viewerID] {
		t.Fatalf("Viewer %d missing from the unrestricted roster", viewerID)
	}

	patch := MakeAuthRequest(t, server, http.MethodPatch,
		fmt.Sprintf("/v2/workspaces/%d", workspaceID),
		map[string]any{"restrict_assignees_to_members": true})
	defer patch.Body.Close()
	AssertStatusCode(t, patch, http.StatusOK)
	var patched struct {
		RestrictAssigneesToMembers bool `json:"restrict_assignees_to_members"`
	}
	DecodeJSON(t, patch, &patched)
	if !patched.RestrictAssigneesToMembers {
		t.Fatal("PATCH response did not echo restrict_assignees_to_members=true")
	}
	if !readFlag() {
		t.Fatal("restrict_assignees_to_members was not persisted")
	}

	after := assignableIDs()
	for _, id := range []int{editorID, administratorID} {
		if !after[id] {
			t.Errorf("Editor/Administrator %d missing from the restricted roster", id)
		}
	}
	if after[viewerID] {
		t.Error("Viewer listed in a members-only roster")
	}

	// The field is not nullable; an explicit null is an invalid request.
	nullPatch := MakeAuthRequest(t, server, http.MethodPatch,
		fmt.Sprintf("/v2/workspaces/%d", workspaceID),
		map[string]any{"restrict_assignees_to_members": nil})
	defer nullPatch.Body.Close()
	AssertStatusCode(t, nullPatch, http.StatusBadRequest)

	// A workspace member without workspace.admin cannot change the switch.
	cookie, _ := CreateAuthCredentialsForUser(t, server, viewerName, viewerPassword)
	denied := MakeAuthRequestWithToken(t, server, cookie, http.MethodPatch,
		fmt.Sprintf("/v2/workspaces/%d", workspaceID),
		map[string]any{"restrict_assignees_to_members": false})
	defer denied.Body.Close()
	AssertStatusCode(t, denied, http.StatusNotFound)
	if !readFlag() {
		t.Fatal("a denied PATCH changed restrict_assignees_to_members")
	}
}
