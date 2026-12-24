package tests

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"
)

func scriptAction(t *testing.T, name, source string) map[string]interface{} {
	return scriptActionWithTrigger(t, name, source, "manual")
}

func scriptActionWithTrigger(t *testing.T, name, source, trigger string) map[string]interface{} {
	t.Helper()
	config, err := json.Marshal(map[string]any{"source": source})
	if err != nil {
		t.Fatal(err)
	}
	return map[string]interface{}{"name": name, "trigger_type": trigger,
		"nodes": []map[string]interface{}{
			{"id": -1, "node_type": "trigger", "node_config": "{}", "position_x": 0, "position_y": 0},
			{"id": -2, "node_type": "execute_script", "node_config": string(config), "position_x": 100, "position_y": 0}},
		"edges": []map[string]interface{}{{"source_node_id": -1, "target_node_id": -2, "edge_type": "default"}}}
}

func TestExecuteScriptNodeUsesExecutorCredential(t *testing.T) {
	server, _ := StartTestServer(t, GetDBType())
	CreateBearerToken(t, server)
	workspaceID, workspaceKey, _, _ := setupActionWorkspace(t, server)
	itemID := CreateTestItem(t, server, workspaceID, "Script target item")
	source := "const res = windshift.api.request({ method: 'POST', path: '/items/' + context.item_id + '/comments', body: { content: 'from script', is_private: true } }); return { status: res.status };"
	actionID := createTestAction(t, server, workspaceKey, scriptAction(t, "Script comment", source))
	resp := MakeAuthRequest(t, server, http.MethodPost, fmt.Sprintf("/workspaces/%s/actions/%d/execute", workspaceKey, actionID), map[string]interface{}{"item_id": itemID})
	defer resp.Body.Close()
	AssertStatusCode(t, resp, http.StatusOK)
	var result map[string]interface{}
	DecodeJSON(t, resp, &result)
	if result["status"] != "completed" {
		t.Fatalf("status: %v", result["status"])
	}
	comments := GetItemComments(t, server, itemID)
	found := false
	for _, comment := range comments {
		if comment["content"] == "from script" {
			found = true
			if comment["is_private"] != true {
				t.Errorf("comment not private: %v", comment)
			}
		}
	}
	if !found {
		t.Fatalf("missing script comment: %v", comments)
	}
	logsResp := MakeAuthRequest(t, server, http.MethodGet, fmt.Sprintf("/workspaces/%s/actions/%d/logs", workspaceKey, actionID), nil)
	defer logsResp.Body.Close()
	AssertStatusCode(t, logsResp, http.StatusOK)
	var logs []map[string]interface{}
	DecodeJSON(t, logsResp, &logs)
	if len(logs) != 1 {
		t.Fatalf("execution logs: %v", logs)
	}
	trace, _ := logs[0]["execution_trace"].(string)
	if strings.Contains(trace, "crw_") {
		t.Fatalf("trace leaked credential: %s", trace)
	}
}

func TestExecuteScriptNodeRejectsDisallowedRoute(t *testing.T) {
	server, _ := StartTestServer(t, GetDBType())
	CreateBearerToken(t, server)
	workspaceID, workspaceKey, _, _ := setupActionWorkspace(t, server)
	itemID := CreateTestItem(t, server, workspaceID, "Script policy item")
	actionID := createTestAction(t, server, workspaceKey, scriptAction(t, "Script admin probe", "windshift.api.request({ method: 'GET', path: '/admin/users' }); return 1;"))
	resp := MakeAuthRequest(t, server, http.MethodPost, fmt.Sprintf("/workspaces/%s/actions/%d/execute", workspaceKey, actionID), map[string]interface{}{"item_id": itemID})
	defer resp.Body.Close()
	AssertStatusCode(t, resp, http.StatusOK)
	var result map[string]interface{}
	DecodeJSON(t, resp, &result)
	if result["status"] != "failed" {
		t.Fatalf("status: %v", result["status"])
	}
	if comments := GetItemComments(t, server, itemID); len(comments) != 0 {
		t.Fatalf("unexpected side effects: %v", comments)
	}
}

func TestExecuteScriptCrossWorkspaceUsesActorPermissions(t *testing.T) {
	server, _ := StartTestServer(t, GetDBType())
	CreateBearerToken(t, server)
	sourceID, key, _, _ := setupActionWorkspace(t, server)
	allowedID, _ := CreateTestWorkspace(t, server, "Script allowed target", shortKey("SAT"))
	deniedID, _ := CreateTestWorkspace(t, server, "Script denied target", shortKey("SDT"))
	LockDownWorkspace(t, server, deniedID)
	triggerItem := CreateTestItem(t, server, sourceID, "Trigger item")
	allowedItem := CreateTestItem(t, server, allowedID, "Allowed target")
	deniedItem := CreateTestItem(t, server, deniedID, "Denied target")
	actorID, _, _ := CreateTestUserWithCredentials(t, server, "script_executor", "script_executor@test.com")
	AssignWorkspaceRole(t, server, actorID, sourceID, "Administrator")
	AssignWorkspaceRole(t, server, actorID, allowedID, "Administrator")
	source := fmt.Sprintf(`
const allowed = windshift.api.request({method:'POST',path:'/items/%d/comments',body:{content:'authorized cross-workspace',is_private:true}});
if (allowed.status !== 201) throw new Error('allowed status ' + allowed.status);
const denied = windshift.api.request({method:'POST',path:'/items/%d/comments',body:{content:'must not appear'}});
if (denied.status !== 404) throw new Error('denied status ' + denied.status);
return {allowed:allowed.status,denied:denied.status};`, allowedItem, deniedItem)
	payload := scriptAction(t, "Executor scoped cross-workspace", source)
	payload["actor_user_id"] = actorID
	actionID := createTestAction(t, server, key, payload)
	resp := MakeAuthRequest(t, server, http.MethodPost, fmt.Sprintf("/workspaces/%s/actions/%d/execute", key, actionID), map[string]any{"item_id": triggerItem})
	defer resp.Body.Close()
	AssertStatusCode(t, resp, http.StatusOK)
	var result map[string]any
	DecodeJSON(t, resp, &result)
	if result["status"] != "completed" {
		var message, trace string
		if err := server.server.DB().QueryRow(`SELECT error_message, execution_trace FROM action_execution_logs WHERE action_id = ?`, actionID).Scan(&message, &trace); err != nil {
			t.Fatal(err)
		}
		t.Fatalf("executor permission contract: %v; error=%s trace=%s", result, message, trace)
	}
	comments := GetItemComments(t, server, allowedItem)
	if len(comments) != 1 || comments[0]["content"] != "authorized cross-workspace" {
		t.Fatalf("allowed write: %v", comments)
	}
	if comments := GetItemComments(t, server, deniedItem); len(comments) != 0 {
		t.Fatalf("actor inherited triggering admin access: %v", comments)
	}
	var recordedActor int
	if err := server.server.DB().QueryRow(`SELECT effective_actor_user_id FROM action_execution_logs WHERE action_id = ?`, actionID).Scan(&recordedActor); err != nil {
		t.Fatal(err)
	}
	if recordedActor != actorID {
		t.Fatalf("execution attribution = %d, want effective actor %d", recordedActor, actorID)
	}
}

func TestScriptTransitionCommentStaysPrivateAfterPrivateTrigger(t *testing.T) {
	server, _ := StartTestServer(t, GetDBType())
	CreateBearerToken(t, server)
	workspaceID, workspaceKey, statusIDs, _ := setupActionWorkspace(t, server)
	itemID := CreateTestItem(t, server, workspaceID, "Private trigger item")
	source := fmt.Sprintf("windshift.api.request({ method: 'POST', path: '/items/' + context.item_id + '/transition', body: { to_status_id: %d, fields: { comment: 'script transition note' } } }); return 1;", statusIDs[1])
	actionID := createTestAction(t, server, workspaceKey, scriptActionWithTrigger(t, "Private trigger transition", source, "comment_created"))
	resp := MakeAuthRequest(t, server, http.MethodPost, fmt.Sprintf("/items/%d/comments", itemID), map[string]interface{}{"content": "internal note", "is_private": true})
	AssertStatusCode(t, resp, http.StatusCreated)
	resp.Body.Close()
	waitForActionLog(t, server, workspaceKey, actionID, "completed", 15*time.Second)
	comments := GetItemComments(t, server, itemID)
	for _, comment := range comments {
		if comment["content"] == "script transition note" {
			if comment["is_private"] != true {
				t.Fatalf("transition comment must stay private: %#v", comment)
			}
			return
		}
	}
	t.Fatalf("missing transition comment: %v", comments)
}
