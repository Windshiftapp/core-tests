//go:build test

package tests

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"testing"
)

func TestWorkspaceCollectionCatalogScopeAndVolume(t *testing.T) {
	server, cleanup := StartIsolatedTestServer(t, GetDBType())
	defer cleanup()
	CreateBearerToken(t, server)
	workspace, _ := CreateTestWorkspace(t, server, "Active catalog", shortKey("CAT"))
	other, _ := CreateTestWorkspace(t, server, "Other catalog", shortKey("COT"))
	for index := 0; index < 311; index++ {
		body := map[string]any{"name": fmt.Sprintf("Catalog %03d", index), "ql_query": ""}
		if index < 105 {
			body["workspace_id"] = workspace
		} else if index < 310 {
			body["workspace_id"] = other
		}
		response := MakeAuthRequest(t, server, http.MethodPost, "/v2/collections", body)
		if response.StatusCode != http.StatusCreated {
			t.Fatalf("create collection %d: %d", index, response.StatusCode)
		}
		response.Body.Close()
	}
	read := func(filter string, expected int) (int, int) {
		t.Helper()
		requests, bytes, count := 0, 0, 0
		for page, total := 1, 1; page <= total; page++ {
			response := MakeAuthRequest(t, server, http.MethodGet, fmt.Sprintf("/v2/collections?page_size=100&page=%d%s", page, filter), nil)
			raw, err := io.ReadAll(response.Body)
			response.Body.Close()
			if err != nil {
				t.Fatal(err)
			}
			if response.StatusCode != http.StatusOK {
				t.Fatalf("catalog: %d %s", response.StatusCode, raw)
			}
			var doc struct {
				Data []struct {
					ID          int
					WorkspaceID *int `json:"workspace_id"`
				} `json:"data"`
				Pagination struct {
					TotalPages int `json:"total_pages"`
				} `json:"pagination"`
			}
			if err := json.Unmarshal(raw, &doc); err != nil {
				t.Fatal(err)
			}
			if filter != "" {
				for _, collection := range doc.Data {
					if collection.WorkspaceID == nil || *collection.WorkspaceID != workspace {
						t.Fatalf("foreign or global collection in workspace picker: %+v", collection)
					}
				}
			}
			count += len(doc.Data)
			requests++
			bytes += len(raw)
			total = doc.Pagination.TotalPages
		}
		if count != expected {
			t.Fatalf("catalog returned %d records, want %d", count, expected)
		}
		return requests, bytes
	}
	oldRequests, oldBytes := read("", 311)
	newRequests, newBytes := read(fmt.Sprintf("&workspace_id=%d", workspace), 105)
	if newRequests != 2 || oldRequests != 4 || newBytes >= oldBytes {
		t.Fatalf("unexpected costs: global=%d/%d scoped=%d/%d", oldRequests, oldBytes, newRequests, newBytes)
	}
	t.Logf("API-created catalog fixture: global records=311 requests=%d bytes=%d; workspace records=105 requests=%d bytes=%d", oldRequests, oldBytes, newRequests, newBytes)
}
