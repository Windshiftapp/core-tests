//go:build test

package jira

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"

	"golang.org/x/time/rate"
)

func newDataCenterAssetsTestClient(t *testing.T, handler http.HandlerFunc) *dataCenterClient {
	t.Helper()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	return &dataCenterClient{
		baseURL:    server.URL + "/rest/api/2",
		authHeader: "Bearer pat",
		httpClient: server.Client(),
		limiter:    rate.NewLimiter(rate.Inf, 1),
	}
}

// insightObjectsPage serves the legacy Insight AQL shape: page-based, ignoring
// maxResults, with a server-chosen page size and 1-based startIndex.
func insightObjectsPage(w http.ResponseWriter, r *http.Request, total, pageSize int) {
	page, _ := strconv.Atoi(r.URL.Query().Get("page"))
	if page < 1 {
		page = 1
	}
	start := (page - 1) * pageSize
	entries := make([]map[string]any, 0, pageSize)
	for index := start; index < start+pageSize && index < total; index++ {
		entries = append(entries, map[string]any{"id": index + 1, "label": fmt.Sprintf("obj-%d", index)})
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{
		"objectEntries":    entries,
		"totalFilterCount": total,
		"pageObjectSize":   pageSize,
	})
}

// TestDataCenterSearchObjectsMapsOffsetToInsightPage proves the adapter pages by
// the server-chosen page size, not the requested one, and reports the window it
// actually returned.
func TestDataCenterSearchObjectsMapsOffsetToInsightPage(t *testing.T) {
	t.Parallel()

	var pages []string
	client := newDataCenterAssetsTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		pages = append(pages, r.URL.Query().Get("page"))
		insightObjectsPage(w, r, 60, 25)
	})

	result, err := client.SearchObjects(context.Background(), ObjectSearchOptions{
		ObjectSchemaID: "1",
		StartAt:        25,
		PageSize:       100, // ignored by the legacy endpoint
	})
	if err != nil {
		t.Fatalf("SearchObjects() error = %v", err)
	}
	if len(pages) != 1 || pages[0] != "2" {
		t.Fatalf("requested pages = %v, want [2]", pages)
	}
	if result.StartIndex != 25 || result.ToIndex != 50 {
		t.Fatalf("window = [%d,%d), want [25,50)", result.StartIndex, result.ToIndex)
	}
	if len(result.ObjectEntries) != 25 || result.ObjectEntries[0].Label != "obj-25" {
		t.Fatalf("entries = %d starting at %q, want 25 starting at obj-25", len(result.ObjectEntries), result.ObjectEntries[0].Label)
	}
	if result.IsLast {
		t.Fatal("IsLast = true, want false while 60 objects remain")
	}
	if result.TotalFilterCount != 60 || result.PageSize != 25 {
		t.Fatalf("total/pageSize = %d/%d, want 60/25", result.TotalFilterCount, result.PageSize)
	}
}

// TestDataCenterSearchObjectsSlicesUnalignedOffset proves an offset that is not
// a page boundary still starts exactly where the caller asked.
func TestDataCenterSearchObjectsSlicesUnalignedOffset(t *testing.T) {
	t.Parallel()

	client := newDataCenterAssetsTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		insightObjectsPage(w, r, 60, 25)
	})

	result, err := client.SearchObjects(context.Background(), ObjectSearchOptions{ObjectSchemaID: "1", StartAt: 10})
	if err != nil {
		t.Fatalf("SearchObjects() error = %v", err)
	}
	if result.StartIndex != 10 {
		t.Fatalf("StartIndex = %d, want the requested offset 10", result.StartIndex)
	}
	if len(result.ObjectEntries) != 15 || result.ObjectEntries[0].Label != "obj-10" {
		t.Fatalf("entries = %d starting at %q, want 15 starting at obj-10", len(result.ObjectEntries), result.ObjectEntries[0].Label)
	}
}

// TestDataCenterSearchObjectsReportsExhaustionFromTotal proves the legacy
// response's missing isLast is derived from the offset plus returned rows.
func TestDataCenterSearchObjectsReportsExhaustionFromTotal(t *testing.T) {
	t.Parallel()

	client := newDataCenterAssetsTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		insightObjectsPage(w, r, 30, 25)
	})

	last, err := client.SearchObjects(context.Background(), ObjectSearchOptions{ObjectSchemaID: "1", StartAt: 25})
	if err != nil {
		t.Fatalf("SearchObjects() error = %v", err)
	}
	if len(last.ObjectEntries) != 5 || !last.IsLast {
		t.Fatalf("entries = %d IsLast = %t, want 5/true", len(last.ObjectEntries), last.IsLast)
	}

	beyond, err := client.SearchObjects(context.Background(), ObjectSearchOptions{ObjectSchemaID: "1", StartAt: 50})
	if err != nil {
		t.Fatalf("SearchObjects() error = %v", err)
	}
	if len(beyond.ObjectEntries) != 0 || !beyond.IsLast {
		t.Fatalf("entries = %d IsLast = %t, want 0/true past the end", len(beyond.ObjectEntries), beyond.IsLast)
	}
}

// TestDataCenterListObjectSchemasUnwrapsEnvelope covers the legacy envelope,
// which nests schemas under `objectschemas` rather than `values`.
func TestDataCenterListObjectSchemasUnwrapsEnvelope(t *testing.T) {
	t.Parallel()

	client := newDataCenterAssetsTestClient(t, func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"objectschemas":[{"id":1,"name":"Windshift Harness","objectSchemaKey":"WSH"}]}`))
	})

	schemas, err := client.ListObjectSchemas(context.Background())
	if err != nil {
		t.Fatalf("ListObjectSchemas() error = %v", err)
	}
	if len(schemas) != 1 || schemas[0].Name != "Windshift Harness" || schemas[0].ObjectSchemaKey != "WSH" {
		t.Fatalf("schemas = %#v, want one Windshift Harness/WSH", schemas)
	}
}
