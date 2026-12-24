package tests

import (
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"testing"
)

func TestLabelFilterMembershipChanges(t *testing.T) {
	t.Parallel()
	server, cleanup := StartTestServer(t, GetDBType())
	defer cleanup()
	CreateBearerToken(t, server)
	ws, _ := CreateTestWorkspace(t, server, "Label refresh", shortKey("LR"))
	item := CreateTestItem(t, server, ws, "Check label membership")
	ready := createLabelFx(t, server, ws, "ready", "#ef4444")
	done := createLabelFx(t, server, ws, "tested", "#22c55e")
	filter := "&sub_ql=" + url.QueryEscape(`label = "ready" AND status_completed = false`)
	since := getV2Changes(t, server, ws, filter).Watermark
	check := func(changed, removed []int) {
		t.Helper()
		got := getV2Changes(t, server, ws, fmt.Sprintf("&since=%d%s", since, filter))
		if !slices.Equal(got.Changed, changed) || !slices.Equal(got.Removed, removed) || got.Reload {
			t.Errorf("changes since %d = %+v; want changed %v removed %v", since, got, changed, removed)
		}
		if len(changed)+len(removed) == 0 && got.Watermark != since {
			t.Errorf("unchanged labels advanced cursor from %d to %d", since, got.Watermark)
		}
		since = got.Watermark
	}
	path := fmt.Sprintf("/v2/items/%d/labels", item)
	write := func(method, endpoint string, body any, status int) {
		t.Helper()
		resp := MakeAuthRequest(t, server, method, endpoint, body)
		defer resp.Body.Close()
		AssertStatusCode(t, resp, status)
	}
	write(http.MethodPut, path, map[string]any{"label_ids": []int{ready.ID}}, http.StatusOK)
	check([]int{item}, nil)
	write(http.MethodPut, path, map[string]any{"label_ids": []int{ready.ID}}, http.StatusOK)
	check(nil, nil)
	write(http.MethodPut, path, map[string]any{"label_ids": []int{done.ID}}, http.StatusOK)
	check(nil, []int{item})
	write(http.MethodPost, path, map[string]any{"label_id": ready.ID}, http.StatusOK)
	check([]int{item}, nil)
	write(http.MethodDelete, fmt.Sprintf("%s/%d", path, ready.ID), nil, http.StatusNoContent)
	check(nil, []int{item})
	write(http.MethodPost, "/v2/items/bulk-labels", map[string]any{"item_ids": []int{item}, "add": []int{ready.ID}}, http.StatusOK)
	check([]int{item}, nil)
}

func TestLabelTreeMatchesAndSort(t *testing.T) {
	t.Parallel()
	server, cleanup := StartTestServer(t, GetDBType())
	defer cleanup()
	CreateBearerToken(t, server)
	ws, _ := CreateTestWorkspace(t, server, "Tree labels", shortKey("TL"))
	types := GetItemTypes(t, server, GetDefaultConfigurationSet(t, server))
	epic := createHierarchicalItem(t, server, ws, "Parent", types["Epic"], 0)
	story := createHierarchicalItem(t, server, ws, "Child", types["Story"], epic)
	task := createHierarchicalItem(t, server, ws, "Leaf", types["Task"], story)
	sub := createHierarchicalItem(t, server, ws, "Subtask", types["Sub-task"], task)
	alpha := createLabelFx(t, server, ws, "alpha", "#ef4444")
	zulu := createLabelFx(t, server, ws, "Zulu", "#22c55e")
	setItemLabels(t, server, epic, []int{zulu.ID})
	setItemLabels(t, server, task, []int{zulu.ID, alpha.ID})
	setItemLabels(t, server, sub, []int{zulu.ID})
	for _, tc := range []struct {
		query string
		want  []int
	}{
		{"&min_level=2&sub_ql=" + url.QueryEscape(`label = "Zulu"`), []int{task, sub}},
		{"&sort=labels", []int{task, epic, sub, story}},
		{"&sort=-labels", []int{epic, sub, task, story}},
	} {
		t.Run(tc.query, func(t *testing.T) {
			resp := MakeAuthRequest(t, server, http.MethodGet, fmt.Sprintf("/v2/items?workspace_id=%d%s", ws, tc.query), nil)
			defer resp.Body.Close()
			AssertStatusCode(t, resp, http.StatusOK)
			var ids []int
			for _, row := range decodeV2ItemList(t, resp) {
				ids = append(ids, intField(row, "id"))
			}
			if !slices.Equal(ids, tc.want) {
				t.Fatalf("item IDs = %v, want %v", ids, tc.want)
			}
		})
	}
}
