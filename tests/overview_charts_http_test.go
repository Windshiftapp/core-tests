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
)

type overviewChartsDocument struct {
	Data struct {
		From                 string `json:"from"`
		To                   string `json:"to"`
		Timezone             string `json:"timezone"`
		CompletionDefinition string `json:"completion_definition"`
		Buckets              []struct {
			Date      string `json:"date"`
			Created   *int   `json:"created,omitempty"`
			Completed *int   `json:"completed,omitempty"`
		} `json:"buckets"`
	} `json:"data"`
}

func TestOverviewChartsHTTPCompleteCountsAndPayload(t *testing.T) {
	server, cleanup := StartTestServer(t, GetDBType())
	defer cleanup()
	CreateBearerToken(t, server)
	workspaceID, _ := CreateTestWorkspace(t, server, "Overview volume", shortKey("OVVL"))
	var createdAt time.Time
	var firstItemID int
	for i := 0; i < 1007; i++ {
		response := MakeAuthRequest(t, server, http.MethodPost, "/v2/items", map[string]any{
			"workspace_id": workspaceID, "title": fmt.Sprintf("Chart fixture %04d", i), "description": strings.Repeat("overview payload ", 128),
		})
		if response.StatusCode != http.StatusCreated {
			t.Fatalf("create %d: status %d", i, response.StatusCode)
		}
		var doc struct {
			Data struct {
				ID        int       `json:"id"`
				CreatedAt time.Time `json:"created_at"`
			} `json:"data"`
		}
		DecodeJSON(t, response, &doc)
		response.Body.Close()
		if i == 0 {
			createdAt = doc.Data.CreatedAt
			firstItemID = doc.Data.ID
		}
		if doc.Data.CreatedAt.UTC().Format(time.DateOnly) != createdAt.UTC().Format(time.DateOnly) {
			t.Fatal("fixture crossed a UTC day boundary")
		}
	}
	date := createdAt.UTC().Format(time.DateOnly)
	response := MakeAuthRequest(t, server, http.MethodGet, fmt.Sprintf("/v2/workspaces/%d/overview-charts?from=%s&to=%s&series=created", workspaceID, date, date), nil)
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		t.Fatalf("aggregate status = %d", response.StatusCode)
	}
	var doc overviewChartsDocument
	DecodeJSON(t, response, &doc)
	if len(doc.Data.Buckets) != 1 || doc.Data.Buckets[0].Created == nil || *doc.Data.Buckets[0].Created != 1007 || doc.Data.Buckets[0].Completed != nil {
		t.Fatalf("incomplete created counts: %+v", doc.Data)
	}
	aggregateJSON, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	// Compare the historical one-page chart input with the bounded aggregate,
	// using the same API-created dataset rather than a synthetic item body.
	list := MakeAuthRequest(t, server, http.MethodGet, fmt.Sprintf("/v2/items?workspace_id=%d&page_size=1000", workspaceID), nil)
	defer list.Body.Close()
	if list.StatusCode != http.StatusOK {
		t.Fatalf("list status = %d", list.StatusCode)
	}
	listJSON, err := io.ReadAll(list.Body)
	if err != nil {
		t.Fatal(err)
	}
	if len(aggregateJSON) >= len(listJSON)/10 {
		t.Fatalf("aggregate %d bytes not bounded against list %d bytes", len(aggregateJSON), len(listJSON))
	}
	t.Logf("API-created fixture: items=1007, historical chart input=%d bytes (one truncated page), aggregate=%d bytes (one complete response)", len(listJSON), len(aggregateJSON))
	collectionResponse := MakeAuthRequest(t, server, http.MethodPost, "/v2/collections", map[string]any{
		"name": "One included item", "workspace_id": workspaceID, "ql_query": `title = "Chart fixture 0000"`,
	})
	defer collectionResponse.Body.Close()
	if collectionResponse.StatusCode != http.StatusCreated {
		t.Fatalf("create collection: %d", collectionResponse.StatusCode)
	}
	var collection struct {
		Data struct{ ID int } `json:"data"`
	}
	DecodeJSON(t, collectionResponse, &collection)
	filtered := MakeAuthRequest(t, server, http.MethodGet, fmt.Sprintf("/v2/workspaces/%d/overview-charts?from=%s&to=%s&collection_id=%d", workspaceID, date, date, collection.Data.ID), nil)
	defer filtered.Body.Close()
	if filtered.StatusCode != http.StatusOK {
		t.Fatalf("filtered status = %d", filtered.StatusCode)
	}
	var filteredDoc overviewChartsDocument
	DecodeJSON(t, filtered, &filteredDoc)
	if len(filteredDoc.Data.Buckets) != 1 || *filteredDoc.Data.Buckets[0].Created != 1 {
		t.Fatalf("filtered document = %+v", filteredDoc.Data)
	}
	statuses := MakeAuthRequest(t, server, http.MethodGet, fmt.Sprintf("/v2/workspaces/%d/statuses", workspaceID), nil)
	defer statuses.Body.Close()
	var catalog struct {
		Data []struct {
			ID   int
			Name string
		} `json:"data"`
	}
	DecodeJSON(t, statuses, &catalog)
	statusIDs := map[string]int{}
	for _, status := range catalog.Data {
		statusIDs[status.Name] = status.ID
	}
	for _, name := range []string{"Done"} {
		if statusIDs[name] == 0 {
			t.Fatalf("missing status %s", name)
		}
		transition := MakeAuthRequest(t, server, http.MethodPost, fmt.Sprintf("/v2/items/%d/transition", firstItemID), map[string]any{"to_status_id": statusIDs[name]})
		if transition.StatusCode != http.StatusOK {
			t.Fatalf("transition %s: %d", name, transition.StatusCode)
		}
		transition.Body.Close()
	}
	edit := MakeAuthRequest(t, server, http.MethodPatch, fmt.Sprintf("/v2/items/%d", firstItemID), map[string]any{"title": "Edited completed item"})
	if edit.StatusCode != http.StatusOK {
		t.Fatalf("edit status = %d", edit.StatusCode)
	}
	edit.Body.Close()
	completed := MakeAuthRequest(t, server, http.MethodGet, fmt.Sprintf("/v2/workspaces/%d/overview-charts?from=%s&to=%s&series=completed", workspaceID, date, date), nil)
	defer completed.Body.Close()
	if completed.StatusCode != http.StatusOK {
		t.Fatalf("completion status = %d", completed.StatusCode)
	}
	var completedDoc overviewChartsDocument
	DecodeJSON(t, completed, &completedDoc)
	if len(completedDoc.Data.Buckets) != 1 || *completedDoc.Data.Buckets[0].Completed != 1 || completedDoc.Data.Buckets[0].Created != nil {
		t.Fatalf("completion after edit = %+v", completedDoc.Data)
	}
}

func TestOverviewChartsHTTPAuthorizationAndValidation(t *testing.T) {
	server, cleanup := StartTestServer(t, GetDBType())
	defer cleanup()
	CreateBearerToken(t, server)
	workspaceID, _ := CreateTestWorkspace(t, server, "Overview restricted", shortKey("OVPR"))
	otherID, _ := CreateTestWorkspace(t, server, "Overview other", shortKey("OVOT"))
	memberID, _, _ := CreateTestUserWithCredentials(t, server, "overviewmember", "overviewmember@test.local")
	AssignWorkspaceRole(t, server, memberID, workspaceID, "Viewer")
	userID, _, password := CreateTestUserWithCredentials(t, server, "overviewviewer", "overviewviewer@test.local")
	AssignWorkspaceRole(t, server, userID, otherID, "Viewer")
	_, token := CreateAuthCredentialsForUser(t, server, "overviewviewer", password)
	path := func(id int) string {
		return fmt.Sprintf("/rest/api/v2/workspaces/%d/overview-charts?from=2030-01-01&to=2030-01-02", id)
	}
	denied := MakeBearerRequestWithToken(t, server, token, http.MethodGet, path(workspaceID), nil)
	defer denied.Body.Close()
	if denied.StatusCode != http.StatusNotFound {
		t.Fatalf("denied status = %d", denied.StatusCode)
	}
	var denial struct {
		Error struct{ Code, Message string } `json:"error"`
	}
	DecodeJSON(t, denied, &denial)
	if denial.Error.Code != "not_found" || denial.Error.Message != "Overview scope not found" {
		t.Fatalf("denial = %+v", denial)
	}
	private := MakeAuthRequest(t, server, http.MethodPost, "/v2/collections", map[string]any{"name": "Private overview", "workspace_id": otherID, "ql_query": "", "is_private": true})
	defer private.Body.Close()
	if private.StatusCode != http.StatusCreated {
		t.Fatalf("private collection status = %d", private.StatusCode)
	}
	var collection struct {
		Data struct{ ID int } `json:"data"`
	}
	DecodeJSON(t, private, &collection)
	privateDenied := MakeBearerRequestWithToken(t, server, token, http.MethodGet, path(otherID)+fmt.Sprintf("&collection_id=%d", collection.Data.ID), nil)
	defer privateDenied.Body.Close()
	if privateDenied.StatusCode != http.StatusNotFound {
		t.Fatalf("private collection denial = %d", privateDenied.StatusCode)
	}
	DecodeJSON(t, privateDenied, &denial)
	if denial.Error.Code != "not_found" || denial.Error.Message != "Overview scope not found" {
		t.Fatalf("private denial = %+v", denial)
	}
	foreign := MakeAuthRequest(t, server, http.MethodGet, fmt.Sprintf("/v2/workspaces/%d/overview-charts?from=2030-01-01&to=2030-01-02&collection_id=%d", workspaceID, collection.Data.ID), nil)
	defer foreign.Body.Close()
	if foreign.StatusCode != http.StatusNotFound {
		t.Fatalf("foreign collection status = %d", foreign.StatusCode)
	}
	for _, query := range []string{"", "?from=bad&to=2030-01-01", "?from=2030-01-02&to=2030-01-01", "?from=2028-01-01&to=2030-01-01", "?from=2030-01-01&to=2030-01-01&series=", "?from=2030-01-01&to=2030-01-01&series=wrong", "?from=2030-01-01&to=2030-01-01&collection_id=0"} {
		t.Run(query, func(t *testing.T) {
			r := MakeAuthRequest(t, server, http.MethodGet, fmt.Sprintf("/v2/workspaces/%d/overview-charts%s", workspaceID, query), nil)
			defer r.Body.Close()
			if r.StatusCode != http.StatusBadRequest {
				t.Fatalf("validation status = %d", r.StatusCode)
			}
			DecodeJSON(t, r, &denial)
			if denial.Error.Code != "invalid_request" {
				t.Fatalf("validation code = %q", denial.Error.Code)
			}
		})
	}
}

func TestOverviewChartsEmptyDateBoundedDocument(t *testing.T) {
	server, cleanup := StartTestServer(t, GetDBType())
	defer cleanup()
	CreateBearerToken(t, server)
	workspaceID, _ := CreateTestWorkspace(t, server, "Overview charts", shortKey("OVCH"))
	response := MakeAuthRequest(t, server, http.MethodGet,
		fmt.Sprintf("/v2/workspaces/%d/overview-charts?from=2030-01-01&to=2030-01-02", workspaceID), nil)
	defer response.Body.Close()
	AssertStatusCode(t, response, http.StatusOK)
	var doc overviewChartsDocument
	DecodeJSON(t, response, &doc)
	if doc.Data.From != "2030-01-01" || doc.Data.To != "2030-01-02" || doc.Data.Timezone != "UTC" || doc.Data.CompletionDefinition != "first_recorded_completion" {
		t.Fatalf("unexpected aggregate metadata: %+v", doc.Data)
	}
	var dates []string
	for _, bucket := range doc.Data.Buckets {
		dates = append(dates, bucket.Date)
		if bucket.Created == nil || *bucket.Created != 0 || bucket.Completed == nil || *bucket.Completed != 0 {
			t.Fatalf("empty bucket must contain explicit zero counts: %+v", bucket)
		}
	}
	if !reflect.DeepEqual(dates, []string{"2030-01-01", "2030-01-02"}) {
		t.Fatalf("dates = %v", dates)
	}
}
