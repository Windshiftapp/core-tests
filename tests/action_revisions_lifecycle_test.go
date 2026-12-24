package tests

import (
	"database/sql"
	"fmt"
	"net/http"
	"testing"
)

// TestActionRevisionsRemainReadableAfterDeletion proves retained history is
// still reachable once the action row is gone: the endpoint authorizes against
// the workspace and scopes the revision by workspace instead of requiring a
// surviving action.
func TestActionRevisionsRemainReadableAfterDeletion(t *testing.T) {
	server, _ := StartTestServer(t, GetDBType())
	CreateBearerToken(t, server)
	_, workspaceKey, _, _ := setupActionWorkspace(t, server)

	actionID := createTestAction(t, server, workspaceKey, makeSimpleSetFieldAction("Deleted action history", "manual", "description", "persisted"))

	deleteResp := MakeAuthRequest(t, server, http.MethodDelete, fmt.Sprintf("/workspaces/%s/actions/%d", workspaceKey, actionID), nil)
	deleteResp.Body.Close()
	AssertStatusCode(t, deleteResp, http.StatusNoContent)

	var actions int
	if err := server.server.DB().QueryRow(`SELECT COUNT(*) FROM actions WHERE id = ?`, actionID).Scan(&actions); err != nil {
		t.Fatalf("count actions: %v", err)
	}
	if actions != 0 {
		t.Fatal("action row still present after delete")
	}

	listResp := MakeAuthRequest(t, server, http.MethodGet, fmt.Sprintf("/workspaces/%s/actions/%d/revisions", workspaceKey, actionID), nil)
	defer listResp.Body.Close()
	AssertStatusCode(t, listResp, http.StatusOK)
	var list []map[string]any
	DecodeJSON(t, listResp, &list)
	if len(list) != 1 {
		t.Fatalf("retained revision list length = %d, want 1", len(list))
	}
	revisionID := int(list[0]["id"].(float64))

	detailResp := MakeAuthRequest(t, server, http.MethodGet, fmt.Sprintf("/workspaces/%s/actions/%d/revisions/%d", workspaceKey, actionID, revisionID), nil)
	defer detailResp.Body.Close()
	AssertStatusCode(t, detailResp, http.StatusOK)
	var detail map[string]any
	DecodeJSON(t, detailResp, &detail)
	if detail["snapshot"] == nil {
		t.Fatal("retained revision detail has no snapshot")
	}
}

// TestV1PrivilegedActionEditDenialIsAudited proves the v1 adapter audits a
// denied privileged-edit attempt with safe metadata and leaves the actor
// unchanged.
func TestV1PrivilegedActionEditDenialIsAudited(t *testing.T) {
	server, _ := StartTestServer(t, GetDBType())
	CreateBearerToken(t, server)
	workspaceID, workspaceKey, _, _ := setupActionWorkspace(t, server)

	editorID, editorUsername, editorPassword := CreateTestUserWithCredentials(t, server, "v1_privileged_editor", "v1_privileged_editor@test.com")
	AssignWorkspaceRole(t, server, editorID, workspaceID, "Administrator")
	_, editorToken := CreateAuthCredentialsForUser(t, server, editorUsername, editorPassword)

	actionID := createTestAction(t, server, workspaceKey, map[string]any{
		"name":          "V1 privileged action",
		"trigger_type":  "manual",
		"actor_user_id": editorID,
		"nodes": []map[string]any{
			{"id": -1, "node_type": "trigger", "node_config": "{}", "position_x": 0, "position_y": 0},
			{"id": -2, "node_type": "set_field", "node_config": `{"field_name":"description","value":"original"}`, "position_x": 100, "position_y": 0},
		},
		"edges": []map[string]any{
			{"source_node_id": -1, "target_node_id": -2, "edge_type": "default"},
		},
	})

	body := map[string]any{
		"name":         "Tampered via v1",
		"trigger_type": "manual",
		"nodes": []map[string]any{
			{"id": -1, "node_type": "trigger", "node_config": "{}", "position_x": 0, "position_y": 0},
			{"id": -2, "node_type": "set_field", "node_config": `{"field_name":"description","value":"tampered"}`, "position_x": 100, "position_y": 0},
		},
		"edges": []map[string]any{
			{"source_node_id": -1, "target_node_id": -2, "edge_type": "default"},
		},
	}
	resp := MakeBearerRequestWithToken(t, server, editorToken, http.MethodPut,
		fmt.Sprintf("/rest/api/v1/workspaces/%d/actions/%d", workspaceID, actionID), body)
	defer resp.Body.Close()
	AssertStatusCode(t, resp, http.StatusForbidden)

	var actorUserID sql.NullInt64
	if err := server.server.DB().QueryRow(`SELECT actor_user_id FROM actions WHERE id = ?`, actionID).Scan(&actorUserID); err != nil {
		t.Fatalf("read actor_user_id: %v", err)
	}
	if !actorUserID.Valid || int(actorUserID.Int64) != editorID {
		t.Fatalf("actor_user_id = %v, want unchanged %d", actorUserID, editorID)
	}

	denied := actionAuditDetails(t, server, "access.denied", actionID)
	if len(denied) == 0 {
		t.Fatal("v1 denial was not audited")
	}
	if denied[0]["required_permission"] != "action.set_actor" {
		t.Errorf("denied audit required_permission = %v", denied[0]["required_permission"])
	}
	if _, leaked := denied[0]["nodes"]; leaked {
		t.Error("denied audit leaked the attempted definition")
	}
}
