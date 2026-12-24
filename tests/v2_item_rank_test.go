package tests

import (
	"fmt"
	"net/http"
	"testing"
)

func TestV2ItemRankBlock(t *testing.T) {
	t.Parallel()
	s, cleanup := StartIsolatedTestServer(t, GetDBType())
	t.Cleanup(cleanup)
	CreateBearerToken(t, s)
	ws, _ := CreateTestWorkspace(t, s, "Backlog", shortKey("RANK"))
	other, _ := CreateTestWorkspace(t, s, "Read only", shortKey("VIEW"))
	user, name, password := CreateTestUserWithCredentials(t, s, "rank_editor", "rank_editor@example.test")
	AssignWorkspaceRole(t, s, user, ws, "Editor")
	AssignWorkspaceRole(t, s, user, other, "Viewer")
	editor := CreateBearerTokenForUser(t, s, name, password)
	a := CreateTestItem(t, s, ws, "A")
	b := CreateTestItem(t, s, ws, "B")
	c := CreateTestItem(t, s, ws, "C")
	d := CreateTestItem(t, s, ws, "D")
	e := CreateTestItem(t, s, other, "E")
	rank := func(id int) string {
		t.Helper()
		resp := MakeAuthRequest(t, s, http.MethodGet, fmt.Sprintf("/v2/items/%d", id), nil)
		defer resp.Body.Close()
		AssertStatusCode(t, resp, http.StatusOK)
		var item struct {
			Rank string `json:"frac_index"`
		}
		DecodeJSON(t, resp, &item)
		if item.Rank == "" {
			t.Fatalf("item %d has no rank", id)
		}
		return item.Rank
	}
	move := func(body map[string]any) *http.Response {
		t.Helper()
		return makeSessionRequest(t, http.MethodPatch, fmt.Sprintf("%s/v2/items/%d/rank", s.APIBase, b), editor, body,
			map[string]string{"Content-Type": "application/merge-patch+json", "Sec-Fetch-Site": "none"})
	}
	before := [5]string{rank(a), rank(b), rank(c), rank(d), rank(e)}
	denied := move(map[string]any{"next_item_id": a, "following_item_ids": []int{d, e}})
	lifecycleAPIError(t, denied, http.StatusNotFound, "not_found", "Item not found")
	for _, body := range []map[string]any{
		{"next_item_id": a, "following_item_ids": []int{d, b}},
		{"next_item_id": d, "following_item_ids": []int{d}},
		{"following_item_ids": []int{d}},
		{"next_item_id": a, "following_item_ids": make([]int, 500)},
	} {
		resp := move(body)
		AssertStatusCode(t, resp, http.StatusBadRequest)
		resp.Body.Close()
	}
	stale := move(map[string]any{"previous_item_id": c, "next_item_id": a, "following_item_ids": []int{d}})
	lifecycleAPIError(t, stale, http.StatusConflict, "conflict", "Item order changed; refresh and try again")
	created := MakeAuthRequest(t, s, http.MethodPost, fmt.Sprintf("/v2/workspaces/%d/iterations", ws), map[string]any{
		"name": "Other section", "status": "planned", "start_date": "2027-01-01", "end_date": "2027-01-15",
	})
	AssertStatusCode(t, created, http.StatusCreated)
	var iteration IterationFx
	DecodeJSON(t, created, &iteration)
	created.Body.Close()
	f := CreateTestItem(t, s, ws, "F")
	assigned := MakeAuthRequest(t, s, http.MethodPatch, fmt.Sprintf("/v2/items/%d", f), map[string]any{"iteration_id": iteration.ID})
	AssertStatusCode(t, assigned, http.StatusOK)
	assigned.Body.Close()
	mixed := move(map[string]any{"next_item_id": a, "following_item_ids": []int{d, f}})
	lifecycleAPIError(t, mixed, http.StatusConflict, "conflict", "Item order changed; refresh and try again")
	if after := [5]string{rank(a), rank(b), rank(c), rank(d), rank(e)}; after != before {
		t.Fatalf("rejected block changed ranks: %v -> %v", before, after)
	}
	resp := move(map[string]any{"previous_item_id": a, "next_item_id": c, "following_item_ids": []int{d}})
	AssertStatusCode(t, resp, http.StatusOK)
	resp.Body.Close()
	if rb, rd := rank(b), rank(d); !(before[0] < rb && rb < rd && rd < before[2]) {
		t.Fatalf("want A B D C, got ranks %q %q %q %q", before[0], rb, rd, before[2])
	}
}
