//go:build test

package tests

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"reflect"
	"strings"
	"testing"
	"time"

	"windshift/internal/aitools"
	"windshift/internal/auth"
	"windshift/internal/models"
	"windshift/internal/services"
)

func TestAgentQAToolCatalog(t *testing.T) {
	groups := aitools.StandardCapabilityGroups(aitools.Default)
	for name, scope := range map[string]string{
		"create_test_case":       auth.ScopeTestsWrite,
		"update_test_case":       auth.ScopeTestsWrite,
		"archive_test_case":      auth.ScopeTestsWrite,
		"bulk_test_cases":        auth.ScopeTestsWrite,
		"get_item_test_coverage": auth.ScopeTestsRead,
		"get_test_effectiveness": auth.ScopeTestsRead,
	} {
		t.Run(name, func(t *testing.T) {
			entry, ok := aitools.Default.Lookup(name)
			if !ok {
				t.Fatalf("tool %s is missing", name)
			}
			if !reflect.DeepEqual(entry.Scopes, []string{scope}) {
				t.Fatalf("scopes = %v", entry.Scopes)
			}
			found := false
			for _, group := range groups {
				if group.Key != aitools.CapabilityTests {
					continue
				}
				for _, tool := range group.Tools {
					if tool.Name == name {
						found = true
					}
				}
			}
			if !found {
				t.Fatal("tool is absent from Standard tests capability")
			}
		})
	}
	for _, scope := range auth.DefaultCodingAgentRunScopes {
		if scope == auth.ScopeTestsWrite {
			t.Fatal("default coding-agent scopes must not grant tests:write")
		}
	}
}

func qaRequest[T any](t *testing.T, ts *TestServer, method, path string, body any, status int) T {
	t.Helper()
	var resp *http.Response
	if method == http.MethodPatch {
		raw, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		resp = gherkinAuthRequest(t, ts, method, path, "application/merge-patch+json", string(raw))
	} else {
		resp = MakeAuthRequest(t, ts, method, path, body)
	}
	defer resp.Body.Close()
	if resp.StatusCode != status {
		raw, _ := io.ReadAll(resp.Body)
		t.Fatalf("%s %s: status %d, want %d: %s", method, path, resp.StatusCode, status, raw)
	}
	var result T
	DecodeJSON(t, resp, &result)
	return result
}

func TestAgentQAMCPLifecycleSearchAndPaging(t *testing.T) {
	ts, cleanup := StartTestServer(t, GetDBType())
	defer cleanup()
	CreateBearerToken(t, ts)
	wsID, _ := CreateTestWorkspace(t, ts, "QA MCP", shortKey("QAM"))
	foreignWS, _ := CreateTestWorkspace(t, ts, "QA foreign", shortKey("QAF"))
	path := fmt.Sprintf("/v2/workspaces/%d/test-cases", wsID)
	folder := qaRequest[models.TestFolder](t, ts, http.MethodPost, fmt.Sprintf("/v2/workspaces/%d/test-folders", wsID), map[string]any{"name": "Login"}, 201)
	label := qaRequest[models.TestLabel](t, ts, http.MethodPost, fmt.Sprintf("/v2/workspaces/%d/test-labels", wsID), map[string]any{"name": "Security"}, 201)
	session := dialMCP(t, ts)
	var created models.TestCase
	callTool(t, session, "create_test_case", map[string]any{"workspace_id": wsID, "title": "Expired login", "folder_id": folder.ID, "status": "draft", "label_ids": []int{label.ID},
		"steps": []map[string]string{{"action": "Submit expired token", "data": "fixture=synthetic-2184", "expected": "Reject authentication"}}}, &created)
	if created.ID == 0 || created.Format != "steps" || created.Status != "draft" {
		t.Fatalf("created = %+v", created)
	}
	var detail struct {
		Title  string
		Format string
		Steps  []models.TestStep
		Labels []string
	}
	callTool(t, session, "get_test_case", map[string]any{"workspace_id": wsID, "test_case_id": created.ID}, &detail)
	if detail.Title != "Expired login" || detail.Format != "steps" || len(detail.Steps) != 1 || detail.Steps[0].Expected != "Reject authentication" || !reflect.DeepEqual(detail.Labels, []string{"Security"}) {
		t.Fatalf("detail = %+v", detail)
	}
	var updated models.TestCase
	callTool(t, session, "update_test_case", map[string]any{"workspace_id": wsID, "test_case_id": created.ID, "title": "Reject expired login", "clear_folder": true,
		"steps": []map[string]string{{"action": "Submit expired token", "data": "fixture=synthetic-2184", "expected": "HTTP 401; session absent"}}}, &updated)
	persisted := qaRequest[models.TestCase](t, ts, http.MethodGet, fmt.Sprintf("%s/%d", path, created.ID), nil, 200)
	if persisted.Title != "Reject expired login" || persisted.FolderID != nil || len(persisted.TestSteps) != 1 || persisted.TestSteps[0].Expected != "HTTP 401; session absent" || len(persisted.Labels) != 1 {
		t.Fatalf("persisted = %+v", persisted)
	}

	// The page is summaries only, spans folders by default, and includes a real filtered total.
	for i := 0; i < 52; i++ {
		qaRequest[models.TestCase](t, ts, http.MethodPost, path, map[string]any{"title": fmt.Sprintf("Login %02d", i), "folder_id": folder.ID, "label_ids": []int{label.ID}}, 201)
	}
	qaRequest[models.TestCase](t, ts, http.MethodPost, fmt.Sprintf("/v2/workspaces/%d/test-cases", foreignWS), map[string]any{"title": "Foreign login"}, 201)
	var first, second struct {
		TestCases            []map[string]any `json:"test_cases"`
		Total, Limit, Offset int
		Retrieval            string
	}
	callTool(t, session, "list_test_cases", map[string]any{"workspace_id": wsID}, &first)
	callTool(t, session, "list_test_cases", map[string]any{"workspace_id": wsID, "offset": 50}, &second)
	if len(first.TestCases) != 50 || first.Total != 53 || first.Limit != 50 || first.Retrieval != "lexical" || len(second.TestCases) != 3 || second.Total != 53 {
		t.Fatalf("pages = %+v / %+v", first, second)
	}
	seen := map[int]bool{}
	for _, page := range []struct {
		TestCases            []map[string]any `json:"test_cases"`
		Total, Limit, Offset int
		Retrieval            string
	}{first, second} {
		for _, tc := range page.TestCases {
			id := int(tc["id"].(float64))
			if seen[id] {
				t.Fatalf("duplicate case %d across pages", id)
			}
			seen[id] = true
			if tc["workspace_id"] != float64(wsID) || tc["steps"] != nil || tc["preconditions"] != nil {
				t.Fatalf("not a scoped lean summary: %v", tc)
			}
		}
	}
	var filtered struct {
		TestCases []struct {
			ID     int
			Status string
		} `json:"test_cases"`
		Total int
	}
	callTool(t, session, "list_test_cases", map[string]any{"workspace_id": wsID, "q": "SYNTHETIC-2184", "label_id": label.ID, "limit": 1}, &filtered)
	if filtered.Total != 1 || len(filtered.TestCases) != 1 || filtered.TestCases[0].ID != created.ID {
		t.Fatalf("step-data search = %+v", filtered)
	}
	callTool(t, session, "list_test_cases", map[string]any{"workspace_id": wsID, "folder_id": folder.ID, "q": "login", "offset": 51}, &filtered)
	if filtered.Total != 52 || len(filtered.TestCases) != 1 {
		t.Fatalf("folder page = %+v", filtered)
	}
	for _, args := range []map[string]any{{"limit": 101}, {"limit": -1}, {"offset": -1}} {
		args["workspace_id"] = wsID
		var denial map[string]string
		callToolError(t, session, "list_test_cases", args, &denial)
		if denial["error"] != "limit must be 1..100 and offset must be nonnegative" {
			t.Fatalf("bounds denial = %v", denial)
		}
	}
	callTool(t, session, "archive_test_case", map[string]any{"workspace_id": wsID, "test_case_id": created.ID}, &updated)
	if updated.Status != "inactive" {
		t.Fatalf("archive = %+v", updated)
	}
	callTool(t, session, "list_test_cases", map[string]any{"workspace_id": wsID, "q": "synthetic-2184"}, &filtered)
	if filtered.Total != 0 {
		t.Fatalf("archived case visible by default: %+v", filtered)
	}
	callTool(t, session, "list_test_cases", map[string]any{"workspace_id": wsID, "q": "synthetic-2184", "include_archived": true}, &filtered)
	if filtered.Total != 1 || filtered.TestCases[0].Status != "inactive" {
		t.Fatalf("include archived = %+v", filtered)
	}
	persisted = qaRequest[models.TestCase](t, ts, http.MethodGet, fmt.Sprintf("%s/%d", path, created.ID), nil, 200)
	if len(persisted.TestSteps) != 1 || persisted.TestSteps[0].Data != "fixture=synthetic-2184" {
		t.Fatalf("archive lost authored data: %+v", persisted)
	}
}

func TestAgentQAAuthoringDenialsHaveNoSideEffects(t *testing.T) {
	ts, cleanup := StartTestServer(t, GetDBType())
	defer cleanup()
	CreateBearerToken(t, ts)
	wsID, _ := CreateTestWorkspace(t, ts, "QA permissions", shortKey("QAP"))
	foreignWS, _ := CreateTestWorkspace(t, ts, "QA boundary", shortKey("QAB"))
	LockDownWorkspace(t, ts, wsID)
	LockDownWorkspace(t, ts, foreignWS)
	path := fmt.Sprintf("/v2/workspaces/%d/test-cases", wsID)
	created := qaRequest[models.TestCase](t, ts, http.MethodPost, path, map[string]any{"title": "Unchanged", "status": "draft"}, 201)
	foreignCase := qaRequest[models.TestCase](t, ts, http.MethodPost, fmt.Sprintf("/v2/workspaces/%d/test-cases", foreignWS), map[string]any{"title": "Foreign"}, 201)
	foreignFolder := qaRequest[models.TestFolder](t, ts, http.MethodPost, fmt.Sprintf("/v2/workspaces/%d/test-folders", foreignWS), map[string]any{"name": "Foreign"}, 201)
	foreignLabel := qaRequest[models.TestLabel](t, ts, http.MethodPost, fmt.Sprintf("/v2/workspaces/%d/test-labels", foreignWS), map[string]any{"name": "Foreign"}, 201)
	viewerID, username, password := CreateTestUserWithCredentials(t, ts, "qa-viewer", "qa-viewer@example.invalid")
	AssignWorkspaceRole(t, ts, viewerID, wsID, "Viewer")
	writeToken := createTokenWithScopesAsUser(t, ts, username, password, []string{"mcp:access", "tests:write"})
	viewer := dialMCPWithToken(t, ts, writeToken)
	for _, route := range []struct {
		method, path string
		body         any
	}{
		{http.MethodGet, fmt.Sprintf("/rest/api/v2/workspaces/%d/test-coverage/items/%d", wsID, CreateTestItem(t, ts, wsID, "Protected criterion")), nil},
		{http.MethodGet, fmt.Sprintf("/rest/api/v2/workspaces/%d/test-reports/effectiveness", wsID), nil},
		{http.MethodPost, fmt.Sprintf("/rest/api/v2/workspaces/%d/test-cases/bulk", wsID), map[string]any{"operation": "archive", "test_case_ids": []int{created.ID}}},
	} {
		resp := MakeBearerRequestWithToken(t, ts, writeToken, route.method, route.path, route.body)
		var denial map[string]any
		DecodeJSON(t, resp, &denial)
		_ = resp.Body.Close()
		if resp.StatusCode != 404 || !reflect.DeepEqual(denial["error"], map[string]any{"code": "not_found", "message": "Resource not found"}) {
			t.Fatalf("permission denial %s: %d %v", route.path, resp.StatusCode, denial)
		}
	}
	for _, tool := range []string{"get_item_test_coverage", "get_test_effectiveness"} {
		args := map[string]any{"workspace_id": wsID}
		if tool == "get_item_test_coverage" {
			args["item_id"] = created.ID
		}
		var denied map[string]string
		callToolError(t, viewer, tool, args, &denied)
		want := "workspace not found"
		if tool == "get_item_test_coverage" {
			want = "item not found"
		}
		if !reflect.DeepEqual(denied, map[string]string{"error": want}) {
			t.Fatalf("%s permission denial: %v", tool, denied)
		}
	}
	for _, targetWS := range []int{wsID, foreignWS, 2147483647} {
		var denied map[string]string
		callToolError(t, viewer, "create_test_case", map[string]any{"workspace_id": targetWS, "title": "Forbidden"}, &denied)
		if !reflect.DeepEqual(denied, map[string]string{"error": "workspace not found"}) {
			t.Fatalf("create denial = %v", denied)
		}
		for _, tool := range []string{"update_test_case", "archive_test_case"} {
			callToolError(t, viewer, tool, map[string]any{"workspace_id": targetWS, "test_case_id": created.ID}, &denied)
			if !reflect.DeepEqual(denied, map[string]string{"error": "test case not found"}) {
				t.Fatalf("%s denial = %v", tool, denied)
			}
		}
	}
	readToken := createTokenWithScopesAsUser(t, ts, "admin", "testpass123", []string{"mcp:access", "tests:read"})
	req, err := http.NewRequest(http.MethodPost, ts.BaseURL+"/mcp", strings.NewReader(fmt.Sprintf(`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"create_test_case","arguments":{"workspace_id":%d,"title":"Forbidden"}}}`, wsID)))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+readToken)
	req.Header.Set("Content-Type", "application/json")
	response, err := testHTTPClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	var scopeDenial map[string]string
	if err := json.NewDecoder(response.Body).Decode(&scopeDenial); err != nil {
		t.Fatal(err)
	}
	if response.StatusCode != 403 || !reflect.DeepEqual(scopeDenial, map[string]string{"error": "token missing required scope: tests:write"}) {
		t.Fatalf("scope denial = %d / %v", response.StatusCode, scopeDenial)
	}
	admin := dialMCP(t, ts)
	for _, args := range []map[string]any{
		{"test_case_id": foreignCase.ID, "title": "Forbidden move"},
		{"test_case_id": created.ID, "folder_id": foreignFolder.ID, "title": "Forbidden folder"},
		{"test_case_id": created.ID, "label_ids": []int{foreignLabel.ID}, "title": "Forbidden label"},
	} {
		args["workspace_id"] = wsID
		var denied map[string]string
		callToolError(t, admin, "update_test_case", args, &denied)
		if !reflect.DeepEqual(denied, map[string]string{"error": "test case not found"}) {
			t.Fatalf("boundary denial = %v", denied)
		}
	}
	var denied map[string]string
	callToolError(t, admin, "create_test_case", map[string]any{"workspace_id": wsID, "title": "Forbidden", "folder_id": foreignFolder.ID}, &denied)
	if denied["error"] != "test case not found" {
		t.Fatalf("foreign create denial = %v", denied)
	}
	persisted := qaRequest[models.TestCase](t, ts, http.MethodGet, fmt.Sprintf("%s/%d", path, created.ID), nil, 200)
	if persisted.Title != "Unchanged" || persisted.Status != "draft" || persisted.FolderID != nil {
		t.Fatalf("denial mutated case: %+v", persisted)
	}
	var listed struct {
		TestCases []struct{ ID int } `json:"test_cases"`
		Total     int
	}
	callTool(t, admin, "list_test_cases", map[string]any{"workspace_id": wsID, "include_archived": true}, &listed)
	if listed.Total != 1 {
		t.Fatalf("denial created cases: %+v", listed)
	}
}

func TestAgentQACaseEditsValidateBeforeAnyWrite(t *testing.T) {
	ts, cleanup := StartTestServer(t, GetDBType())
	defer cleanup()
	CreateBearerToken(t, ts)
	wsID, _ := CreateTestWorkspace(t, ts, "QA atomic edits", shortKey("QAT"))
	path := fmt.Sprintf("/v2/workspaces/%d/test-cases", wsID)
	session := dialMCP(t, ts)
	var tc models.TestCase
	const source = "Feature: Login\nScenario: Reject expired tokens\nGiven an expired token\nWhen it is submitted\nThen access is denied\n"
	callTool(t, session, "create_test_case", map[string]any{"workspace_id": wsID, "title": "Reject expired tokens", "format": "bdd", "gherkin": source}, &tc)
	var detail struct {
		Format string
		BDD    *models.TestCaseBDD
	}
	callTool(t, session, "get_test_case", map[string]any{"workspace_id": wsID, "test_case_id": tc.ID}, &detail)
	if detail.Format != "bdd" || detail.BDD == nil || detail.BDD.Gherkin != source {
		t.Fatalf("agent BDD detail = %+v", detail)
	}
	invalid := qaRequest[map[string]any](t, ts, http.MethodPatch, fmt.Sprintf("%s/%d", path, tc.ID), map[string]any{"gherkin": strings.ReplaceAll(source, "Reject expired tokens", "Changed source"), "priority": "invalid"}, 400)
	if invalid["error"].(map[string]any)["message"] != "invalid priority value: must be low, medium, high, or critical" {
		t.Fatalf("validation=%v", invalid)
	}
	persisted := qaRequest[models.TestCase](t, ts, http.MethodGet, fmt.Sprintf("%s/%d", path, tc.ID), nil, 200)
	if persisted.Title != tc.Title || persisted.BDD.Gherkin != source {
		t.Fatalf("invalid edit partially persisted: %+v", persisted)
	}
	steps := qaRequest[models.TestCase](t, ts, http.MethodPost, path, map[string]any{"title": "Keep steps", "steps": []map[string]string{{"action": "Submit token", "expected": "401"}}}, 201)
	before := qaRequest[models.TestCase](t, ts, http.MethodGet, fmt.Sprintf("%s/%d", path, steps.ID), nil, 200)
	qaRequest[map[string]any](t, ts, http.MethodPatch, fmt.Sprintf("%s/%d", path, steps.ID), map[string]any{"title": "Must not persist", "steps": []map[string]string{{"action": ""}}}, 400)
	after := qaRequest[models.TestCase](t, ts, http.MethodGet, fmt.Sprintf("%s/%d", path, steps.ID), nil, 200)
	if after.Title != before.Title || !reflect.DeepEqual(after.TestSteps, before.TestSteps) {
		t.Fatalf("invalid steps partially persisted: before=%+v after=%+v", before, after)
	}
	qaRequest[models.TestCase](t, ts, http.MethodPatch, fmt.Sprintf("%s/%d", path, steps.ID), map[string]any{"steps": []any{}, "label_ids": []int{}}, 200)
	after = qaRequest[models.TestCase](t, ts, http.MethodGet, fmt.Sprintf("%s/%d", path, steps.ID), nil, 200)
	if len(after.TestSteps) != 0 || len(after.Labels) != 0 {
		t.Fatalf("explicit empty arrays did not clear: %+v", after)
	}
}

func TestAgentQABulkPreflightAndPerItemResults(t *testing.T) {
	ts, cleanup := StartIsolatedTestServer(t, GetDBType())
	defer cleanup()
	CreateBearerToken(t, ts)
	wsID, _ := CreateTestWorkspace(t, ts, "QA bulk", shortKey("QAU"))
	foreignWS, _ := CreateTestWorkspace(t, ts, "QA bulk foreign", shortKey("QUF"))
	path := fmt.Sprintf("/v2/workspaces/%d/test-cases", wsID)
	batch := qaRequest[services.TestCaseBulkResult](t, ts, http.MethodPost, path+"/bulk", map[string]any{"operation": "create", "cases": []map[string]any{{"title": "First"}, {"title": ""}, {"title": "Third"}}}, 200)
	if len(batch.Results) != 3 || !batch.Results[0].Success || batch.Results[1].Success || batch.Results[1].Error != "test case title is required" || !batch.Results[2].Success || batch.Results[2].Index != 2 {
		t.Fatalf("batch result = %+v", batch)
	}
	first, third := batch.Results[0].TestCaseID, batch.Results[2].TestCaseID
	foreign := qaRequest[models.TestCase](t, ts, http.MethodPost, fmt.Sprintf("/v2/workspaces/%d/test-cases", foreignWS), map[string]any{"title": "Foreign"}, 201)
	for _, ids := range [][]int{{first, foreign.ID}, {first, 2147483647}} {
		denial := qaRequest[map[string]any](t, ts, http.MethodPost, path+"/bulk", map[string]any{"operation": "archive", "test_case_ids": ids}, 404)
		if !reflect.DeepEqual(denial["error"], map[string]any{"code": "not_found", "message": "Resource not found"}) {
			t.Fatalf("bulk denial = %v", denial)
		}
		got := qaRequest[models.TestCase](t, ts, http.MethodGet, fmt.Sprintf("%s/%d", path, first), nil, 200)
		if got.Status != "active" {
			t.Fatalf("preflight allowed partial write: %+v", got)
		}
	}
	tooMany := make([]map[string]string, 51)
	for i := range tooMany {
		tooMany[i] = map[string]string{"title": "Over cap"}
	}
	invalid := qaRequest[map[string]any](t, ts, http.MethodPost, path+"/bulk", map[string]any{"operation": "create", "cases": tooMany}, 400)
	if invalid["error"].(map[string]any)["message"] != "batch must contain 1..50 cases" {
		t.Fatalf("batch cap = %v", invalid)
	}
	session := dialMCP(t, ts)
	var updated services.TestCaseBulkResult
	callTool(t, session, "bulk_test_cases", map[string]any{"workspace_id": wsID, "operation": "update", "test_case_ids": []int{first, third}, "patch": map[string]any{"status": "draft", "steps": []map[string]string{{"action": "Inspect result", "expected": "Exact value"}}}}, &updated)
	if len(updated.Results) != 2 || !updated.Results[0].Success || !updated.Results[1].Success {
		t.Fatalf("bulk update = %+v", updated)
	}
	for _, id := range []int{first, third} {
		got := qaRequest[models.TestCase](t, ts, http.MethodGet, fmt.Sprintf("%s/%d", path, id), nil, 200)
		if got.Status != "draft" || len(got.TestSteps) != 1 || got.TestSteps[0].Expected != "Exact value" {
			t.Fatalf("bulk state = %+v", got)
		}
	}
	audits := qaRequest[[]struct {
		ResourceID int    `json:"resource_id"`
		UserID     int    `json:"user_id"`
		Source     string `json:"source"`
		Success    bool   `json:"success"`
	}](t, ts, http.MethodGet, "/v2/admin/audit-logs?resource_type=test_case&action_type=test_case.update&page_size=100", nil, 200)
	if len(audits) != 2 {
		t.Fatalf("each bulk mutation must have one audit: %+v", audits)
	}
	seenAudits := map[int]bool{}
	for _, audit := range audits {
		if audit.UserID != 1 || !audit.Success || audit.Source != "mcp" || (audit.ResourceID != first && audit.ResourceID != third) || seenAudits[audit.ResourceID] {
			t.Fatalf("unattributed bulk audit: %+v", audits)
		}
		seenAudits[audit.ResourceID] = true
	}
}

func TestAgentQAItemCoverageReportsExplicitCriteria(t *testing.T) {
	ts, cleanup := StartTestServer(t, GetDBType())
	defer cleanup()
	CreateBearerToken(t, ts)
	wsID, _ := CreateTestWorkspace(t, ts, "QA coverage", shortKey("QAC"))
	foreignWS, _ := CreateTestWorkspace(t, ts, "QA coverage foreign", shortKey("QCF"))
	root := CreateTestItem(t, ts, wsID, "Login acceptance")
	criterion := func(title string) int {
		item := qaRequest[models.Item](t, ts, http.MethodPost, "/v2/items", map[string]any{"workspace_id": wsID, "title": title, "parent_id": root}, 201)
		return item.ID
	}
	one, two := criterion("Expired token is rejected"), criterion("Valid token is accepted")
	path := fmt.Sprintf("/v2/workspaces/%d/test-coverage/items/%d", wsID, root)
	session := dialMCP(t, ts)
	var tc models.TestCase
	callTool(t, session, "create_test_case", map[string]any{"workspace_id": wsID, "title": "Expired token"}, &tc)
	var foreign models.TestCase
	callTool(t, session, "create_test_case", map[string]any{"workspace_id": foreignWS, "title": "Foreign token"}, &foreign)
	link := func(itemID, caseID int) {
		callTool(t, session, "add_link", map[string]any{"source_type": "item", "source_id": itemID, "target_type": "test_case", "target_id": caseID, "link_type": "Tests"}, nil)
	}
	uncovered := qaRequest[services.ItemTestCoverage](t, ts, http.MethodGet, path, nil, 200)
	if uncovered.Covered != 0 || uncovered.Uncovered != 2 || uncovered.Basis != "direct_children" {
		t.Fatalf("uncovered = %+v", uncovered)
	}
	link(one, tc.ID)
	link(two, foreign.ID)
	partial := qaRequest[services.ItemTestCoverage](t, ts, http.MethodGet, path, nil, 200)
	if partial.Covered != 1 || partial.Uncovered != 1 || partial.Criteria[0].ItemID != one || !partial.Criteria[0].Covered || partial.Criteria[0].TestCases[0].ID != tc.ID || partial.Criteria[1].Covered || len(partial.Criteria[1].TestCases) != 0 {
		t.Fatalf("partial = %+v", partial)
	}
	link(two, tc.ID)
	var covered services.ItemTestCoverage
	callTool(t, session, "get_item_test_coverage", map[string]any{"workspace_id": wsID, "item_id": root}, &covered)
	if covered.Covered != 2 || covered.Uncovered != 0 || covered.Truncated {
		t.Fatalf("covered = %+v", covered)
	}
	callTool(t, session, "archive_test_case", map[string]any{"workspace_id": wsID, "test_case_id": tc.ID}, nil)
	uncovered = qaRequest[services.ItemTestCoverage](t, ts, http.MethodGet, path, nil, 200)
	if uncovered.Covered != 0 || uncovered.Uncovered != 2 {
		t.Fatalf("inactive cases counted: %+v", uncovered)
	}
	denied := qaRequest[map[string]any](t, ts, http.MethodGet, fmt.Sprintf("/v2/workspaces/%d/test-coverage/items/%d", foreignWS, root), nil, 404)
	if !reflect.DeepEqual(denied["error"], map[string]any{"code": "not_found", "message": "Resource not found"}) {
		t.Fatalf("coverage boundary = %v", denied)
	}
}

func TestAgentQAEffectivenessIncludesEvidenceAndZeroExecutions(t *testing.T) {
	ts, cleanup := StartTestServer(t, GetDBType())
	defer cleanup()
	CreateBearerToken(t, ts)
	wsID, _ := CreateTestWorkspace(t, ts, "QA effectiveness", shortKey("QAE"))
	path := fmt.Sprintf("/v2/workspaces/%d", wsID)
	session := dialMCP(t, ts)
	ids := make([]int, 3)
	for i, title := range []string{"Finds a defect", "Always passes", "Never executed"} {
		var tc models.TestCase
		callTool(t, session, "create_test_case", map[string]any{"workspace_id": wsID, "title": title}, &tc)
		ids[i] = tc.ID
	}
	plan := qaRequest[map[string]any](t, ts, http.MethodPost, path+"/test-plans", map[string]any{"name": "QA plan"}, 201)
	planID := int(plan["id"].(float64))
	for _, id := range ids[:2] {
		qaRequest[map[string]any](t, ts, http.MethodPost, fmt.Sprintf("%s/test-plans/%d/test-cases", path, planID), map[string]any{"test_case_id": id}, 200)
	}
	run := qaRequest[map[string]any](t, ts, http.MethodPost, path+"/test-runs", map[string]any{"name": "QA run", "plan_id": planID}, 201)
	runID := int(run["id"].(float64))
	for i, status := range []string{"failed", "passed"} {
		callTool(t, session, "record_test_result", map[string]any{"workspace_id": wsID, "run_id": runID, "test_case_id": ids[i], "status": status}, nil)
	}
	results := qaRequest[[]models.TestResult](t, ts, http.MethodGet, fmt.Sprintf("%s/test-runs/%d/results", path, runID), nil, 200)
	var resultID int
	var executed time.Time
	for _, result := range results {
		if result.TestCaseID == ids[0] {
			resultID = result.ID
			executed = *result.ExecutedAt
		}
	}
	itemTypes := qaRequest[[]models.ItemType](t, ts, http.MethodGet, "/v2/item-types", nil, 200)
	bugType := 0
	for _, typ := range itemTypes {
		if typ.BuiltinKey == "bug" {
			bugType = typ.ID
		}
	}
	if bugType == 0 {
		t.Fatal("missing Bug item type")
	}
	for _, title := range []string{"Defect one", "Defect two"} {
		bug := CreateTestItemWithType(t, ts, wsID, title, bugType)
		qaRequest[map[string]any](t, ts, http.MethodPost, fmt.Sprintf("%s/test-results/%d/items", path, resultID), map[string]any{"item_id": bug}, 200)
	}
	window := "?since=" + executed.Add(-time.Hour).UTC().Format(time.RFC3339) + "&until=" + executed.Add(time.Hour).UTC().Format(time.RFC3339)
	report := qaRequest[services.TestEffectivenessReport](t, ts, http.MethodGet, path+"/test-reports/effectiveness"+window, nil, 200)
	if report.Total != 3 || len(report.Cases) != 3 || report.Cases[0].TestCaseID != ids[0] || report.Definition == "" {
		t.Fatalf("report = %+v", report)
	}
	if !strings.Contains(report.Definition, "independently sample a mutable ranking") {
		t.Fatalf("missing pagination consistency warning: %s", report.Definition)
	}
	first := report.Cases[0]
	if first.Executions != 1 || first.Failed != 1 || first.LinkedDefects != 2 || first.DefectFindingExecutions != 1 || first.DefectFindingRate == nil || *first.DefectFindingRate != 1 || first.Evidence != "observed_defect_finding" {
		t.Fatalf("findings inflated or wrong: %+v", first)
	}
	if report.Cases[1].Passed != 1 || report.Cases[1].Evidence != "no_linked_defects" || report.Cases[1].DefectFindingRate == nil || *report.Cases[1].DefectFindingRate != 0 {
		t.Fatalf("no links = %+v", report.Cases[1])
	}
	if report.Cases[2].Executions != 0 || report.Cases[2].Evidence != "no_executions" || report.Cases[2].DefectFindingRate != nil {
		t.Fatalf("zero execution = %+v", report.Cases[2])
	}
	var toolReport services.TestEffectivenessReport
	callTool(t, session, "get_test_effectiveness", map[string]any{"workspace_id": wsID, "since": report.Since.Format(time.RFC3339), "until": report.Until.Format(time.RFC3339), "limit": 1, "offset": 1}, &toolReport)
	if toolReport.Total != 3 || len(toolReport.Cases) != 1 || toolReport.Cases[0].TestCaseID != ids[1] {
		t.Fatalf("tool page = %+v", toolReport)
	}
	outside := qaRequest[services.TestEffectivenessReport](t, ts, http.MethodGet, path+"/test-reports/effectiveness?since=2020-01-01T00:00:00Z&until=2020-01-02T00:00:00Z", nil, 200)
	for _, tc := range outside.Cases {
		if tc.Executions != 0 || tc.LinkedDefects != 0 || tc.Evidence != "no_executions" {
			t.Fatalf("window leak = %+v", tc)
		}
	}
	callTool(t, session, "record_test_result", map[string]any{"workspace_id": wsID, "run_id": runID, "test_case_id": ids[1], "status": "failed"}, nil)
	changed := qaRequest[services.TestEffectivenessReport](t, ts, http.MethodGet, path+"/test-reports/effectiveness"+window, nil, 200)
	for _, tc := range changed.Cases {
		if tc.TestCaseID == ids[1] && (tc.Executions != 1 || tc.Failed != 1 || tc.LinkedDefects != 0 || tc.Evidence != "failures_without_linked_defects") {
			t.Fatalf("edited result counted as extra execution: %+v", tc)
		}
	}
	milestone := qaRequest[map[string]any](t, ts, http.MethodPost, path+"/milestones", map[string]any{"name": "QA release"}, 201)
	qaRequest[map[string]any](t, ts, http.MethodPatch, fmt.Sprintf("%s/test-plans/%d", path, planID), map[string]any{"milestone_id": milestone["id"]}, 200)
	scoped := qaRequest[services.TestEffectivenessReport](t, ts, http.MethodGet, path+"/test-reports/effectiveness"+window+fmt.Sprintf("&milestone_id=%.0f", milestone["id"].(float64)), nil, 200)
	if scoped.Total != 3 || scoped.Cases[0].LinkedDefects != 2 || scoped.Cases[0].Executions != 1 {
		t.Fatalf("milestone report = %+v", scoped)
	}
	for _, query := range []string{"?since=bad", "?limit=101", "?offset=-1", "?since=2020-01-02T00:00:00Z&until=2020-01-01T00:00:00Z"} {
		invalid := qaRequest[map[string]any](t, ts, http.MethodGet, path+"/test-reports/effectiveness"+query, nil, 400)
		if invalid["error"].(map[string]any)["code"] != "invalid_request" {
			t.Fatalf("invalid report filter = %v", invalid)
		}
	}
}

func TestAgentQACaseEditsPreserveExecutionEvidence(t *testing.T) {
	ts, cleanup := StartTestServer(t, GetDBType())
	defer cleanup()
	CreateBearerToken(t, ts)
	wsID, _ := CreateTestWorkspace(t, ts, "QA history", shortKey("QAH"))
	path := fmt.Sprintf("/v2/workspaces/%d", wsID)
	tc := qaRequest[models.TestCase](t, ts, http.MethodPost, path+"/test-cases", map[string]any{"title": "Executed case", "steps": []map[string]string{{"action": "Submit", "expected": "401"}}}, 201)
	tc = qaRequest[models.TestCase](t, ts, http.MethodGet, fmt.Sprintf("%s/test-cases/%d", path, tc.ID), nil, 200)
	plan := qaRequest[models.TestSet](t, ts, http.MethodPost, path+"/test-plans", map[string]any{"name": "History"}, 201)
	qaRequest[map[string]any](t, ts, http.MethodPost, fmt.Sprintf("%s/test-plans/%d/test-cases", path, plan.ID), map[string]any{"test_case_id": tc.ID}, 200)
	run := qaRequest[models.TestRun](t, ts, http.MethodPost, path+"/test-runs", map[string]any{"name": "History run", "plan_id": plan.ID}, 201)
	stepID := tc.TestSteps[0].ID
	qaRequest[map[string]any](t, ts, http.MethodPatch, fmt.Sprintf("%s/test-runs/%d/steps/%d", path, run.ID, stepID), map[string]any{"status": "failed", "actual_result": "Unexpected session"}, 200)
	before := qaRequest[[]services.TestRunStepResult](t, ts, http.MethodGet, fmt.Sprintf("%s/test-runs/%d/steps", path, run.ID), nil, 200)
	invalid := qaRequest[map[string]any](t, ts, http.MethodPatch, fmt.Sprintf("%s/test-cases/%d", path, tc.ID), map[string]any{"title": "Must not persist", "steps": []any{}}, 400)
	if invalid["error"].(map[string]any)["message"] != "cannot remove steps with execution results; archive this case and create a replacement" {
		t.Fatalf("evidence guard = %v", invalid)
	}
	unchanged := qaRequest[models.TestCase](t, ts, http.MethodGet, fmt.Sprintf("%s/test-cases/%d", path, tc.ID), nil, 200)
	if unchanged.Title != tc.Title || len(unchanged.TestSteps) != 1 || unchanged.TestSteps[0].ID != stepID {
		t.Fatalf("rejected edit mutated case: %+v", unchanged)
	}
	qaRequest[models.TestCase](t, ts, http.MethodPatch, fmt.Sprintf("%s/test-cases/%d", path, tc.ID), map[string]any{"steps": []map[string]string{{"action": "Submit expired token", "expected": "401; session absent"}}, "status": "inactive"}, 200)
	after := qaRequest[[]services.TestRunStepResult](t, ts, http.MethodGet, fmt.Sprintf("%s/test-runs/%d/steps", path, run.ID), nil, 200)
	if len(before) != 1 || len(after) != 1 || before[0].StepID != after[0].StepID || after[0].ActualResult != "Unexpected session" || after[0].Status != "failed" {
		t.Fatalf("execution evidence lost: before=%+v after=%+v", before, after)
	}
}

func TestAgentQACaseAuthoredContentPersists(t *testing.T) {
	ts, cleanup := StartTestServer(t, GetDBType())
	defer cleanup()
	CreateBearerToken(t, ts)
	wsID, _ := CreateTestWorkspace(t, ts, "QA authoring", shortKey("QAA"))
	path := fmt.Sprintf("/v2/workspaces/%d/test-cases", wsID)
	resp := MakeAuthRequest(t, ts, http.MethodPost, path, map[string]any{
		"title": "Reject expired credentials", "status": "draft",
		"preconditions": "Synthetic fixture: qa-fixtures/login-expired@v1; seed 2184. No production data.",
		"steps":         []map[string]string{{"action": "Submit credentials", "data": "user=expired@example.invalid", "expected": "Access denied; no session created"}},
	})
	defer resp.Body.Close()
	AssertStatusCode(t, resp, http.StatusCreated)
	var created struct {
		ID int `json:"id"`
	}
	DecodeJSON(t, resp, &created)
	detailResp := MakeAuthRequest(t, ts, http.MethodGet, fmt.Sprintf("%s/%d", path, created.ID), nil)
	defer detailResp.Body.Close()
	AssertStatusCode(t, detailResp, http.StatusOK)
	var detail struct {
		Status        string                                    `json:"status"`
		Preconditions string                                    `json:"preconditions"`
		Steps         []struct{ Action, Data, Expected string } `json:"test_steps"`
	}
	DecodeJSON(t, detailResp, &detail)
	if detail.Status != "draft" || detail.Preconditions != "Synthetic fixture: qa-fixtures/login-expired@v1; seed 2184. No production data." || len(detail.Steps) != 1 || detail.Steps[0].Data != "user=expired@example.invalid" || detail.Steps[0].Expected != "Access denied; no session created" {
		t.Fatalf("persisted detail = %+v", detail)
	}
}
