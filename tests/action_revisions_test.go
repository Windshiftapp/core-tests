package tests

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"testing"
)

// actionRevisionRows returns the revision rows for an action ordered oldest first.
func actionRevisionRows(t *testing.T, server *TestServer, actionID int) []map[string]any {
	t.Helper()
	rows, err := server.server.DB().Query(`
		SELECT id, revision_number, source, editor_user_id, editor_source, change_summary, changed_fields, snapshot
		FROM action_definition_revisions
		WHERE action_id = ?
		ORDER BY revision_number ASC
	`, actionID)
	if err != nil {
		t.Fatalf("query action revisions: %v", err)
	}
	defer rows.Close()

	var result []map[string]any
	for rows.Next() {
		var (
			id, revisionNumber                                           int
			source, editorSource, changeSummary, changedFields, snapshot string
			editorUserID                                                 sql.NullInt64
		)
		if err := rows.Scan(&id, &revisionNumber, &source, &editorUserID, &editorSource, &changeSummary, &changedFields, &snapshot); err != nil {
			t.Fatalf("scan action revision: %v", err)
		}
		var parsedFields []string
		if err := json.Unmarshal([]byte(changedFields), &parsedFields); err != nil {
			t.Fatalf("decode changed_fields: %v", err)
		}
		var parsedSnapshot map[string]any
		if err := json.Unmarshal([]byte(snapshot), &parsedSnapshot); err != nil {
			t.Fatalf("decode snapshot: %v", err)
		}
		row := map[string]any{
			"id":              id,
			"revision_number": revisionNumber,
			"source":          source,
			"editor_source":   editorSource,
			"change_summary":  changeSummary,
			"changed_fields":  parsedFields,
			"snapshot":        parsedSnapshot,
		}
		if editorUserID.Valid {
			row["editor_user_id"] = int(editorUserID.Int64)
		}
		result = append(result, row)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("iterate action revisions: %v", err)
	}
	return result
}

func actionAuditDetails(t *testing.T, server *TestServer, actionType string, actionID int) []map[string]any {
	t.Helper()
	rows, err := server.server.DB().Query(`
		SELECT details FROM audit_logs
		WHERE action_type = ? AND resource_type = 'automation' AND resource_id = ?
		ORDER BY id ASC
	`, actionType, actionID)
	if err != nil {
		t.Fatalf("query action audit rows: %v", err)
	}
	defer rows.Close()

	var result []map[string]any
	for rows.Next() {
		var raw sql.NullString
		if err := rows.Scan(&raw); err != nil {
			t.Fatalf("scan audit details: %v", err)
		}
		details := map[string]any{}
		if raw.Valid && raw.String != "" {
			if err := json.Unmarshal([]byte(raw.String), &details); err != nil {
				t.Fatalf("decode audit details: %v", err)
			}
		}
		result = append(result, details)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("iterate action audit rows: %v", err)
	}
	return result
}

func hasString(items []string, want string) bool {
	for _, item := range items {
		if item == want {
			return true
		}
	}
	return false
}

// TestActionTemplateApplyPersistsRevision proves the template materializer
// writes the revision and audit row in the same transaction as the action.
func TestActionTemplateApplyPersistsRevision(t *testing.T) {
	server, _ := StartTestServer(t, GetDBType())
	CreateBearerToken(t, server)
	workspaceID, _ := CreateTestWorkspace(t, server, "Template revision", shortKey("TRV"))

	resp := MakeAuthRequest(t, server, http.MethodPost,
		fmt.Sprintf("/workspaces/%d/action-templates/close_subtasks_on_parent_close/apply", workspaceID), nil)
	defer resp.Body.Close()
	AssertStatusCode(t, resp, http.StatusCreated)
	var applied map[string]any
	DecodeJSON(t, resp, &applied)
	actionID := int(applied["action_id"].(float64))

	revisions := actionRevisionRows(t, server, actionID)
	if len(revisions) != 1 {
		t.Fatalf("template revision count = %d, want 1", len(revisions))
	}
	if revisions[0]["source"] != "template_apply" {
		t.Errorf("template revision source = %v, want template_apply", revisions[0]["source"])
	}

	audits := actionAuditDetails(t, server, "automation.create", actionID)
	if len(audits) != 1 {
		t.Fatalf("template automation.create audit rows = %d, want 1", len(audits))
	}
	if audits[0]["context"] != "from_template" {
		t.Errorf("template audit context = %v, want from_template", audits[0]["context"])
	}
	if _, ok := audits[0]["revision_id"]; !ok {
		t.Error("template audit row has no revision_id")
	}
}

// TestActionRevisionsCaptureDefinitionAndAudit proves a successful create
// persists one immutable revision with the full executable snapshot and that
// the audit row carries the revision id.
func TestActionRevisionsCaptureDefinitionAndAudit(t *testing.T) {
	server, _ := StartTestServer(t, GetDBType())
	CreateBearerToken(t, server)
	_, workspaceKey, _, _ := setupActionWorkspace(t, server)

	actionID := createTestAction(t, server, workspaceKey, makeSimpleSetFieldAction("Revision create", "manual", "description", "created"))

	var currentRevisionID sql.NullInt64
	if err := server.server.DB().QueryRow(`SELECT current_revision_id FROM actions WHERE id = ?`, actionID).Scan(&currentRevisionID); err != nil {
		t.Fatalf("read current_revision_id: %v", err)
	}
	if !currentRevisionID.Valid {
		t.Fatal("actions.current_revision_id was not set")
	}

	revisions := actionRevisionRows(t, server, actionID)
	if len(revisions) != 1 {
		t.Fatalf("revision count = %d, want 1", len(revisions))
	}
	revision := revisions[0]
	if revision["revision_number"] != 1 {
		t.Errorf("revision_number = %v, want 1", revision["revision_number"])
	}
	if revision["source"] != "create" {
		t.Errorf("source = %v, want create", revision["source"])
	}
	if _, ok := revision["editor_user_id"]; !ok {
		t.Error("editor_user_id was not recorded")
	}
	if revision["editor_source"] != "USER" {
		t.Errorf("editor_source = %v, want USER", revision["editor_source"])
	}
	snapshot, _ := revision["snapshot"].(map[string]any)
	if snapshot["name"] != "Revision create" {
		t.Errorf("snapshot name = %v", snapshot["name"])
	}
	if snapshot["trigger_type"] != "manual" {
		t.Errorf("snapshot trigger_type = %v", snapshot["trigger_type"])
	}
	nodes, _ := snapshot["nodes"].([]any)
	if len(nodes) != 2 {
		t.Errorf("snapshot node count = %d, want 2", len(nodes))
	}
	edges, _ := snapshot["edges"].([]any)
	if len(edges) != 1 {
		t.Errorf("snapshot edge count = %d, want 1", len(edges))
	}

	audits := actionAuditDetails(t, server, "automation.create", actionID)
	if len(audits) != 1 {
		t.Fatalf("automation.create audit rows = %d, want 1", len(audits))
	}
	if fmt.Sprint(audits[0]["revision_id"]) != fmt.Sprint(int(currentRevisionID.Int64)) {
		t.Errorf("audit revision_id = %v, want %d", audits[0]["revision_id"], currentRevisionID.Int64)
	}

	// The authorized v2 read surface returns the same revision.
	resp := MakeAuthRequest(t, server, http.MethodGet, fmt.Sprintf("/workspaces/%s/actions/%d/revisions", workspaceKey, actionID), nil)
	defer resp.Body.Close()
	AssertStatusCode(t, resp, http.StatusOK)
	var list []map[string]any
	DecodeJSON(t, resp, &list)
	if len(list) != 1 {
		t.Fatalf("v2 revision list length = %d, want 1", len(list))
	}
	if list[0]["source"] != "create" {
		t.Errorf("v2 revision source = %v, want create", list[0]["source"])
	}

	detailResp := MakeAuthRequest(t, server, http.MethodGet, fmt.Sprintf("/workspaces/%s/actions/%d/revisions/%d", workspaceKey, actionID, int(currentRevisionID.Int64)), nil)
	defer detailResp.Body.Close()
	AssertStatusCode(t, detailResp, http.StatusOK)
	var detail map[string]any
	DecodeJSON(t, detailResp, &detail)
	if detail["revision_number"] != float64(1) {
		t.Errorf("v2 revision detail number = %v, want 1", detail["revision_number"])
	}
}

// TestActionUpdateRecordsDiffAndImmutableSnapshot proves an update appends a
// revision whose changed_fields and snapshot describe exactly what changed,
// while the previous revision stays immutable.
func TestActionUpdateRecordsDiffAndImmutableSnapshot(t *testing.T) {
	server, _ := StartTestServer(t, GetDBType())
	CreateBearerToken(t, server)
	_, workspaceKey, _, _ := setupActionWorkspace(t, server)

	actionID := createTestAction(t, server, workspaceKey, makeSimpleSetFieldAction("Revision update", "manual", "description", "before"))

	updatePayload := map[string]any{
		"name": "Revision update renamed",
		"nodes": []map[string]any{
			{"id": -1, "node_type": "trigger", "node_config": "{}", "position_x": 0, "position_y": 0},
			{"id": -2, "node_type": "set_field", "node_config": `{"field_name":"description","value":"after"}`, "position_x": 100, "position_y": 0},
		},
		"edges": []map[string]any{
			{"source_node_id": -1, "target_node_id": -2, "edge_type": "default"},
		},
	}
	resp := MakeAuthRequest(t, server, http.MethodPatch, fmt.Sprintf("/workspaces/%s/actions/%d", workspaceKey, actionID), updatePayload)
	defer resp.Body.Close()
	AssertStatusCode(t, resp, http.StatusOK)

	revisions := actionRevisionRows(t, server, actionID)
	if len(revisions) != 2 {
		t.Fatalf("revision count = %d, want 2", len(revisions))
	}
	first, second := revisions[0], revisions[1]
	if second["revision_number"] != 2 || second["source"] != "update" {
		t.Fatalf("second revision = %#v", second)
	}
	changed, _ := second["changed_fields"].([]string)
	if !hasString(changed, "nodes") || !hasString(changed, "name") {
		t.Errorf("changed_fields = %v, want nodes and name", changed)
	}

	firstSnapshot, _ := first["snapshot"].(map[string]any)
	secondSnapshot, _ := second["snapshot"].(map[string]any)
	if firstSnapshot["name"] != "Revision update" {
		t.Errorf("first snapshot name = %v, want original", firstSnapshot["name"])
	}
	if secondSnapshot["name"] != "Revision update renamed" {
		t.Errorf("second snapshot name = %v, want renamed", secondSnapshot["name"])
	}
	secondNodes, _ := secondSnapshot["nodes"].([]any)
	if len(secondNodes) != 2 {
		t.Fatalf("second snapshot node count = %d", len(secondNodes))
	}
	config, _ := secondNodes[1].(map[string]any)["node_config"].(string)
	if config != `{"field_name":"description","value":"after"}` {
		t.Errorf("second snapshot node config = %s", config)
	}

	audits := actionAuditDetails(t, server, "automation.update", actionID)
	if len(audits) != 1 {
		t.Fatalf("automation.update audit rows = %d, want 1", len(audits))
	}
	if fmt.Sprint(audits[0]["revision_number"]) != "2" {
		t.Errorf("update audit revision_number = %v, want 2", audits[0]["revision_number"])
	}
}

// TestActionExecutionBoundToDefinitionRevision proves an execution records the
// exact revision it ran and keeps that association after the action changes.
func TestActionExecutionBoundToDefinitionRevision(t *testing.T) {
	server, _ := StartTestServer(t, GetDBType())
	CreateBearerToken(t, server)
	workspaceID, workspaceKey, _, _ := setupActionWorkspace(t, server)
	itemID := CreateTestItem(t, server, workspaceID, "Revision-bound execution item")

	actionID := createTestAction(t, server, workspaceKey, makeSimpleSetFieldAction("Revision-bound execution", "manual", "description", "v1"))

	execute := func() {
		t.Helper()
		resp := MakeAuthRequest(t, server, http.MethodPost, fmt.Sprintf("/workspaces/%s/actions/%d/execute", workspaceKey, actionID), map[string]any{"item_id": itemID})
		defer resp.Body.Close()
		AssertStatusCode(t, resp, http.StatusOK)
	}
	execute()

	var firstRevisionID sql.NullInt64
	if err := server.server.DB().QueryRow(`
		SELECT definition_revision_id FROM action_execution_logs
		WHERE action_id = ? ORDER BY id DESC LIMIT 1
	`, actionID).Scan(&firstRevisionID); err != nil {
		t.Fatalf("read first execution revision: %v", err)
	}
	if !firstRevisionID.Valid {
		t.Fatal("first execution log has no definition_revision_id")
	}

	updatePayload := map[string]any{
		"nodes": []map[string]any{
			{"id": -1, "node_type": "trigger", "node_config": "{}", "position_x": 0, "position_y": 0},
			{"id": -2, "node_type": "set_field", "node_config": `{"field_name":"description","value":"v2"}`, "position_x": 100, "position_y": 0},
		},
		"edges": []map[string]any{
			{"source_node_id": -1, "target_node_id": -2, "edge_type": "default"},
		},
	}
	resp := MakeAuthRequest(t, server, http.MethodPatch, fmt.Sprintf("/workspaces/%s/actions/%d", workspaceKey, actionID), updatePayload)
	resp.Body.Close()
	AssertStatusCode(t, resp, http.StatusOK)

	execute()

	rows, err := server.server.DB().Query(`
		SELECT definition_revision_id FROM action_execution_logs
		WHERE action_id = ? ORDER BY id ASC
	`, actionID)
	if err != nil {
		t.Fatalf("query execution revisions: %v", err)
	}
	defer rows.Close()
	var revisionIDs []int
	for rows.Next() {
		var revisionID sql.NullInt64
		if err := rows.Scan(&revisionID); err != nil {
			t.Fatalf("scan execution revision: %v", err)
		}
		if revisionID.Valid {
			revisionIDs = append(revisionIDs, int(revisionID.Int64))
		}
	}
	if len(revisionIDs) != 2 {
		t.Fatalf("execution revisions = %v, want 2 entries", revisionIDs)
	}
	if revisionIDs[0] == revisionIDs[1] {
		t.Fatalf("both executions recorded revision %d; expected the second to bind to the new revision", revisionIDs[0])
	}
	if revisionIDs[0] != int(firstRevisionID.Int64) {
		t.Errorf("first execution revision changed from %d to %d", firstRevisionID.Int64, revisionIDs[0])
	}
}

// TestActionRevisionAccessRequiresManage proves a viewer cannot reconstruct a
// privileged action's executable configuration through the revision surface.
func TestActionRevisionAccessRequiresManage(t *testing.T) {
	server, _ := StartTestServer(t, GetDBType())
	CreateBearerToken(t, server)
	workspaceID, workspaceKey, _, _ := setupActionWorkspace(t, server)
	actionID := createTestAction(t, server, workspaceKey, makeSimpleSetFieldAction("Protected revision", "manual", "description", "secret"))

	viewerID, viewerUsername, viewerPassword := CreateTestUserWithCredentials(t, server, "revision_viewer", "revision_viewer@test.com")
	AssignWorkspaceRole(t, server, viewerID, workspaceID, "Viewer")
	viewerSession := CreateBearerTokenForUser(t, server, viewerUsername, viewerPassword)

	var revisionID int
	if err := server.server.DB().QueryRow(`SELECT id FROM action_definition_revisions WHERE action_id = ?`, actionID).Scan(&revisionID); err != nil {
		t.Fatalf("load revision id: %v", err)
	}

	listResp := MakeAuthRequestWithToken(t, server, viewerSession, http.MethodGet, fmt.Sprintf("/workspaces/%s/actions/%d/revisions", workspaceKey, actionID), nil)
	defer listResp.Body.Close()
	AssertStatusCode(t, listResp, http.StatusNotFound)

	detailResp := MakeAuthRequestWithToken(t, server, viewerSession, http.MethodGet, fmt.Sprintf("/workspaces/%s/actions/%d/revisions/%d", workspaceKey, actionID, revisionID), nil)
	defer detailResp.Body.Close()
	AssertStatusCode(t, detailResp, http.StatusNotFound)
}

// TestPrivilegedActionEditRequiresSetActor proves action.manage alone cannot
// rewrite the executable configuration of an action with a configured actor.
func TestPrivilegedActionEditRequiresSetActor(t *testing.T) {
	server, _ := StartTestServer(t, GetDBType())
	CreateBearerToken(t, server)
	workspaceID, workspaceKey, _, _ := setupActionWorkspace(t, server)

	editorID, editorUsername, editorPassword := CreateTestUserWithCredentials(t, server, "privileged_editor", "privileged_editor@test.com")
	AssignWorkspaceRole(t, server, editorID, workspaceID, "Administrator")
	editorSession := CreateBearerTokenForUser(t, server, editorUsername, editorPassword)

	// The bootstrap admin holds action.set_actor and configures the override.
	actionID := createTestAction(t, server, workspaceKey, map[string]any{
		"name":          "Privileged action",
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

	updatePayload := map[string]any{
		"nodes": []map[string]any{
			{"id": -1, "node_type": "trigger", "node_config": "{}", "position_x": 0, "position_y": 0},
			{"id": -2, "node_type": "set_field", "node_config": `{"field_name":"description","value":"tampered"}`, "position_x": 100, "position_y": 0},
		},
		"edges": []map[string]any{
			{"source_node_id": -1, "target_node_id": -2, "edge_type": "default"},
		},
	}
	resp := MakeAuthRequestWithToken(t, server, editorSession, http.MethodPatch, fmt.Sprintf("/workspaces/%s/actions/%d", workspaceKey, actionID), updatePayload)
	defer resp.Body.Close()
	AssertStatusCode(t, resp, http.StatusNotFound)

	var actorUserID sql.NullInt64
	if err := server.server.DB().QueryRow(`SELECT actor_user_id FROM actions WHERE id = ?`, actionID).Scan(&actorUserID); err != nil {
		t.Fatalf("read actor_user_id: %v", err)
	}
	if !actorUserID.Valid || int(actorUserID.Int64) != editorID {
		t.Fatalf("actor_user_id = %v, want unchanged %d", actorUserID, editorID)
	}

	revisions := actionRevisionRows(t, server, actionID)
	if len(revisions) != 1 {
		t.Fatalf("denied edit wrote %d revisions, want 1", len(revisions))
	}

	denied := actionAuditDetails(t, server, "access.denied", actionID)
	if len(denied) == 0 {
		t.Fatal("denied privileged edit was not audited")
	}
	if denied[0]["required_permission"] != "action.set_actor" {
		t.Errorf("denied audit required_permission = %v", denied[0]["required_permission"])
	}
	if _, leaked := denied[0]["nodes"]; leaked {
		t.Error("denied audit leaked the attempted definition")
	}
}
