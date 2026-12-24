package tests

import (
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"testing"
)

type groupTestSums map[string][]struct {
	Amount   string `json:"amount"`
	Currency string `json:"currency"`
}

type groupTestReport struct {
	Total      int           `json:"total"`
	GroupCount int           `json:"group_count"`
	Sums       groupTestSums `json:"sums"`
	Groups     []struct {
		Key   string        `json:"key"`
		Label string        `json:"label"`
		Count int           `json:"count"`
		Sums  groupTestSums `json:"sums"`
		Items []struct {
			Title string `json:"title"`
		} `json:"items"`
	} `json:"groups"`
}

func TestItemGroupsPlanningLabelsRespectVisibility(t *testing.T) {
	server, cleanup := StartTestServer(t, GetDBType())
	defer cleanup()
	CreateBearerToken(t, server)
	ws, _ := CreateTestWorkspace(t, server, "Report milestones", shortKey("RPM"))
	hidden, _ := CreateTestWorkspace(t, server, "Private milestones", shortKey("MPR"))
	LockDownWorkspace(t, server, hidden)
	field := strconv.Itoa(createV2CustomField(t, server, "Report milestone", "milestone"))
	global := createMilestoneForTest(t, server, "Global release")
	resp := MakeAuthRequest(t, server, http.MethodPost, fmt.Sprintf("/v2/workspaces/%d/milestones", hidden), map[string]any{
		"name": "Secret release", "status": "planning",
	})
	AssertStatusCode(t, resp, http.StatusCreated)
	var private struct{ ID int }
	DecodeJSON(t, resp, &private)
	resp.Body.Close()
	for _, milestone := range []int{global, private.ID} {
		body := createItemRequestBody(t, server, ws, fmt.Sprintf("Release %d", milestone), map[string]any{field: milestone})
		resp := MakeBearerRequest(t, server, http.MethodPost, "/rest/api/v2/items", body)
		AssertStatusCode(t, resp, http.StatusCreated)
		resp.Body.Close()
	}
	id, name, password := CreateTestUserWithCredentials(t, server, "milestone_reader", "milestone_reader@test.com")
	AssignWorkspaceRole(t, server, id, ws, "Viewer")
	token := createTokenWithScopesAsUser(t, server, name, password, []string{"items:read"})
	query := fmt.Sprintf("workspace_id=%d&group_by=custom:%s", ws, field)
	report := readItemGroups(t, server, token, query)
	labels := map[string]string{}
	for _, group := range report.Groups {
		labels[group.Key] = group.Label
	}
	if label, ok := labels[strconv.Itoa(private.ID)]; !ok || label != "" || labels[strconv.Itoa(global)] != "Global release" {
		t.Fatalf("unexpected planning labels: %+v", report)
	}
}

func readItemGroups(t *testing.T, server *TestServer, token, query string) groupTestReport {
	t.Helper()
	resp := MakeBearerRequestWithToken(t, server, token, http.MethodGet, "/rest/api/v2/items/groups?"+query, nil)
	defer resp.Body.Close()
	AssertStatusCode(t, resp, http.StatusOK)
	var report groupTestReport
	DecodeJSON(t, resp, &report)
	return report
}

func TestItemGroupsAcrossPages(t *testing.T) {
	server, cleanup := StartTestServer(t, GetDBType())
	defer cleanup()
	CreateBearerToken(t, server)
	token := server.BearerToken
	ws, _ := CreateTestWorkspace(t, server, "Report", shortKey("RPT"))
	flag := strconv.Itoa(createV2CustomField(t, server, "Delivery flag", "boolean"))
	cost := strconv.Itoa(createV2CustomField(t, server, "Report cost", "number"))
	money := strconv.Itoa(createV2CustomField(t, server, "Report budget", "money"))
	for i, amount := range []float64{1e-13, 0.1, 0.2, 0, 999} {
		fields := map[string]any{cost: amount}
		if i > 0 {
			fields[flag] = i == 3
		}
		if i == 1 || i == 2 {
			fields[money] = map[string]any{"amount": 12.34, "currency": []string{"", "EUR", "USD"}[i]}
		}
		title := fmt.Sprintf("Match %d", i)
		if i == 4 {
			title = "Excluded"
		}
		body := createItemRequestBody(t, server, ws, title, fields)
		body["story_points"] = 2
		body["estimate_minutes"] = 30
		resp := MakeBearerRequest(t, server, http.MethodPost, "/rest/api/v2/items", body)
		AssertStatusCode(t, resp, http.StatusCreated)
		resp.Body.Close()
	}
	scope := fmt.Sprintf("workspace_id=%d&search=Match&sort=title&sum=story_points,estimate,%s,%s", ws, cost, money)
	query := scope + "&group_by=custom:" + flag + "&page_size=1"
	report := readItemGroups(t, server, token, query)
	if report.Total != 4 || report.GroupCount != 3 || len(report.Groups) != 1 ||
		report.Sums[cost][0].Amount != "0.3000000000001" || report.Sums["story_points"][0].Amount != "8" ||
		report.Sums["estimate"][0].Amount != "120" {
		t.Fatalf("first page totals: %+v", report)
	}
	first := report.Groups[0]
	if first.Key != "false" || first.Count != 2 || first.Sums[cost][0].Amount != "0.3" ||
		len(first.Items) != 2 || first.Items[0].Title != "Match 1" {
		t.Fatalf("first group: %+v", first)
	}
	if sums := first.Sums[money]; len(sums) != 2 || sums[0].Currency != "EUR" || sums[1].Currency != "USD" || sums[1].Amount != "12.34" {
		t.Fatalf("mixed currencies: %+v", sums)
	}
	last := readItemGroups(t, server, token, query+"&page=3")
	if last.Groups[0].Key != "none" || last.Total != 4 || last.Groups[0].Sums[cost][0].Amount != "0.0000000000001" {
		t.Fatalf("last group: %+v", last)
	}
	more := readItemGroups(t, server, token, query+"&group_key=false&item_offset=1")
	if len(more.Groups) != 1 || len(more.Groups[0].Items) != 1 || more.Groups[0].Items[0].Title != "Match 2" {
		t.Fatalf("continuation: %+v", more)
	}
	flat := readItemGroups(t, server, token, scope+"&sub_ql="+url.QueryEscape(`title = "Match 1"`))
	if flat.Total != 1 || flat.Sums[cost][0].Amount != "0.1" || len(flat.Groups) != 0 {
		t.Fatalf("filtered ungrouped totals: %+v", flat)
	}
	for _, invalid := range []string{"group_by=system:title", "group_by=custom:" + cost, "sum=" + flag, "sum=title", "group_by=system:status&item_offset=1", "group_by=system:assignee&page_size=101"} {
		resp := MakeBearerRequest(t, server, http.MethodGet, "/rest/api/v2/items/groups?"+invalid, nil)
		AssertStatusCode(t, resp, http.StatusBadRequest)
		resp.Body.Close()
	}
}

func TestItemGroupsVisibility(t *testing.T) {
	server, cleanup := StartTestServer(t, GetDBType())
	defer cleanup()
	CreateBearerToken(t, server)
	visible, _ := CreateTestWorkspace(t, server, "Report A", shortKey("RPA"))
	hidden, _ := CreateTestWorkspace(t, server, "Report B", shortKey("RPB"))
	for _, ws := range []int{visible, hidden} {
		LockDownWorkspace(t, server, ws)
		body := createItemRequestBody(t, server, ws, fmt.Sprintf("Scoped %d", ws), nil)
		body["story_points"] = ws
		resp := MakeBearerRequest(t, server, http.MethodPost, "/rest/api/v2/items", body)
		AssertStatusCode(t, resp, http.StatusCreated)
		resp.Body.Close()
	}
	id, name, password := CreateTestUserWithCredentials(t, server, "group_reader", "group_reader@test.com")
	AssignWorkspaceRole(t, server, id, visible, "Editor")
	token := createTokenWithScopesAsUser(t, server, name, password, []string{"items:read"})
	query := "group_by=system:assignee&sum=story_points&search=Scoped"
	report := readItemGroups(t, server, token, query)
	if report.Total != 1 || len(report.Groups) != 1 || len(report.Groups[0].Items) != 1 || report.Sums["story_points"][0].Amount != strconv.Itoa(visible) {
		t.Fatalf("scope escaped: %+v", report)
	}
	denied := readItemGroups(t, server, token, query+"&group_key=none&workspace_id="+strconv.Itoa(hidden))
	if denied.Total != 0 || len(denied.Groups) != 0 || len(denied.Sums) != 0 {
		t.Fatalf("inaccessible workspace: %+v", denied)
	}
	for _, collection := range []int{createQueueCollection(t, server, visible, "Private report"), createOrderedCollection(t, server, hidden)} {
		resp := MakeBearerRequestWithToken(t, server, token, http.MethodGet, "/rest/api/v2/items/groups?"+query+"&collection_id="+strconv.Itoa(collection), nil)
		AssertStatusCode(t, resp, http.StatusNotFound)
		resp.Body.Close()
	}
	wrongScope := createTokenWithScopesAsUser(t, server, name, password, []string{"workspaces:read"})
	resp := MakeBearerRequestWithToken(t, server, wrongScope, http.MethodGet, "/rest/api/v2/items/groups?"+query, nil)
	AssertStatusCode(t, resp, http.StatusForbidden)
	resp.Body.Close()

	for _, title := range []string{"Alpha", "Beta"} {
		body := createItemRequestBody(t, server, visible, title, nil)
		body["assignee_id"] = id
		resp := MakeBearerRequest(t, server, http.MethodPost, "/rest/api/v2/items", body)
		AssertStatusCode(t, resp, http.StatusCreated)
		resp.Body.Close()
	}
	collection := createOrderedCollection(t, server, visible)
	scope := fmt.Sprintf("collection_id=%d&group_by=system:assignee&sort=-title", collection)
	assigned := readItemGroups(t, server, token, scope)
	if assigned.Total != 2 || len(assigned.Groups) != 1 || assigned.Groups[0].Key != strconv.Itoa(id) || assigned.Groups[0].Items[0].Title != "Beta" {
		t.Fatalf("current user's collection: %+v", assigned)
	}
	next := readItemGroups(t, server, token, scope+"&group_key="+strconv.Itoa(id)+"&item_offset=1")
	if next.Total != 2 || len(next.Groups) != 1 || len(next.Groups[0].Items) != 1 || next.Groups[0].Items[0].Title != "Alpha" {
		t.Fatalf("assignee continuation: %+v", next)
	}
	missing := readItemGroups(t, server, token, scope+"&group_key=none")
	if missing.Total != 0 || len(missing.Groups) != 0 {
		t.Fatalf("collection filter lost: %+v", missing)
	}
}
