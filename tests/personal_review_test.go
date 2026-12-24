package tests

import (
	"fmt"
	"net/http"
	"slices"
	"testing"
	"time"

	"windshift/internal/models"
)

func TestPersonalReviewCompletedItems(t *testing.T) {
	server, _ := StartTestServer(t, GetDBType())
	CreateBearerToken(t, server)
	ownerID, username, password := CreateTestUserWithCredentials(t, server, "review-owner", "review-owner@example.test")
	ownerCookie, ownerBearer := CreateAuthCredentialsForUser(t, server, username, password)
	_, otherName, otherPassword := CreateTestUserWithCredentials(t, server, "review-other", "review-other@example.test")
	otherCookie, otherBearer := CreateAuthCredentialsForUser(t, server, otherName, otherPassword)

	personalWorkspace := func(cookie string) int {
		t.Helper()
		response := MakeAuthRequestWithToken(t, server, cookie, http.MethodGet, "/workspaces/personal", nil)
		defer response.Body.Close()
		AssertStatusCode(t, response, http.StatusCreated)
		var workspace models.Workspace
		DecodeJSON(t, response, &workspace)
		return workspace.ID
	}
	ownerWorkspace := personalWorkspace(ownerCookie)
	otherWorkspace := personalWorkspace(otherCookie)
	sharedWorkspace, _ := CreateTestWorkspace(t, server, "Review shared", "RVSH")

	completedAt := make(map[int]time.Time)
	create := func(token string, workspaceID int, title string, assigneeID *int, done bool) int {
		t.Helper()
		response := MakeBearerRequestWithToken(t, server, token, http.MethodPost, "/rest/api/v2/items", map[string]any{
			"workspace_id": workspaceID, "title": title, "assignee_id": assigneeID,
		})
		defer response.Body.Close()
		AssertStatusCode(t, response, http.StatusCreated)
		var item models.Item
		DecodeJSON(t, response, &item)
		if done {
			transition := MakeBearerRequestWithToken(t, server, token, http.MethodPost,
				fmt.Sprintf("/rest/api/v2/items/%d/transition", item.ID), map[string]any{"to_status_id": 3})
			defer transition.Body.Close()
			AssertStatusCode(t, transition, http.StatusOK)
			historyResponse := MakeBearerRequestWithToken(t, server, token, http.MethodGet,
				fmt.Sprintf("/rest/api/v2/items/%d/history", item.ID), nil)
			defer historyResponse.Body.Close()
			AssertStatusCode(t, historyResponse, http.StatusOK)
			var history []models.ItemHistory
			DecodeJSON(t, historyResponse, &history)
			for _, entry := range history {
				if entry.FieldName == "status_id" && entry.NewValue != nil && *entry.NewValue == "3" {
					completedAt[item.ID] = entry.ChangedAt
				}
			}
			if completedAt[item.ID].IsZero() {
				t.Fatalf("no completion history for item %d", item.ID)
			}
		}
		return item.ID
	}
	personalID := create(ownerBearer, ownerWorkspace, "Unassigned personal completion", nil, true)
	assignedID := create(ownerBearer, ownerWorkspace, "Assigned personal completion", &ownerID, true)
	create(ownerBearer, ownerWorkspace, "Unfinished personal task", nil, false)
	otherID := create(otherBearer, otherWorkspace, "Someone else's completion", nil, true)
	create(server.BearerToken, sharedWorkspace, "Unassigned shared task", nil, true)
	sharedID := create(server.BearerToken, sharedWorkspace, "Assigned shared task", &ownerID, true)

	for _, tc := range []struct {
		name, start, end string
		want             []int
	}{
		{"includes owned and assigned completions", "2000-01-01", "2100-01-01", []int{personalID, assignedID, sharedID}},
		{"empty date range", "2000-01-01", "2000-01-02", []int{}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			response := MakeAuthRequestWithToken(t, server, ownerCookie, http.MethodGet,
				"/reviews/completed-items?start_date="+tc.start+"&end_date="+tc.end, nil)
			defer response.Body.Close()
			AssertStatusCode(t, response, http.StatusOK)
			var items []models.Item
			DecodeJSON(t, response, &items)
			got := make([]int, 0, len(items))
			for _, item := range items {
				got = append(got, item.ID)
				if item.CompletedAt == nil || !item.CompletedAt.Equal(completedAt[item.ID]) {
					t.Errorf("item %d completion = %v, want %v", item.ID, item.CompletedAt, completedAt[item.ID])
				}
			}
			slices.Sort(got)
			slices.Sort(tc.want)
			if !slices.Equal(got, tc.want) {
				t.Fatalf("completed IDs = %v, want %v", got, tc.want)
			}
		})
	}
	denied := MakeBearerRequestWithToken(t, server, ownerBearer, http.MethodGet, fmt.Sprintf("/rest/api/v2/items/%d", otherID), nil)
	defer denied.Body.Close()
	AssertStatusCode(t, denied, http.StatusNotFound)
}
