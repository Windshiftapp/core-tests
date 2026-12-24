package scm

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"windshift/internal/models"
)

// ghGraphQLCall captures one GraphQL request so tests can assert on the
// operation and its variables.
type ghGraphQLCall struct {
	Query     string
	Variables map[string]any
}

// newGitHubTagServer serves the GraphQL tag query and records every request so
// a test can prove the provider never falls back to per-tag REST calls.
func newGitHubTagServer(t *testing.T, responses []string) (*httptest.Server, *[]string, *[]ghGraphQLCall) {
	t.Helper()
	var paths []string
	var calls []ghGraphQLCall
	call := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.URL.Path)
		if r.URL.Path != "/graphql" {
			t.Errorf("unexpected request path: %s", r.URL.Path)
			http.NotFound(w, r)
			return
		}
		body, err := io.ReadAll(r.Body)
		if err != nil {
			t.Errorf("read body: %v", err)
			return
		}
		var request struct {
			Query     string         `json:"query"`
			Variables map[string]any `json:"variables"`
		}
		if err := json.Unmarshal(body, &request); err != nil {
			t.Errorf("decode request: %v", err)
			return
		}
		calls = append(calls, ghGraphQLCall{Query: request.Query, Variables: request.Variables})
		w.Header().Set("Content-Type", "application/json")
		if call >= len(responses) {
			t.Errorf("unexpected extra GraphQL request (call %d)", call+1)
			_, _ = fmt.Fprint(w, `{"data":{"repository":{"refs":{"pageInfo":{"hasNextPage":false},"nodes":[]}}}}`)
			return
		}
		_, _ = fmt.Fprint(w, responses[call])
		call++
	}))
	t.Cleanup(server.Close)
	return server, &paths, &calls
}

func newGitHubTagProvider(t *testing.T, baseURL string) *GitHubProvider {
	t.Helper()
	provider, err := NewGitHubProvider(ProviderConfig{
		ProviderType:        models.SCMProviderTypeGitHub,
		AuthMethod:          models.SCMAuthMethodPAT,
		BaseURL:             baseURL,
		PersonalAccessToken: "pat-token",
	})
	if err != nil {
		t.Fatal(err)
	}
	return provider
}

// One GraphQL request returns names and dates together, so a repo with many
// tags no longer costs a commit lookup per tag (Windshiftapp/core#534).
func TestGitHubListTagsBatchesDatesAndFiltersPattern(t *testing.T) {
	response := `{"data":{"repository":{"refs":{
		"pageInfo":{"hasNextPage":false,"endCursor":""},
		"nodes":[
			{"name":"v1.2.0","target":{"oid":"aaa","committedDate":"2026-01-03T00:00:00Z"}},
			{"name":"staging-2026","target":{"oid":"bbb","committedDate":"2026-01-02T00:00:00Z"}},
			{"name":"v1.1.0","target":{"oid":"ccc","committedDate":"2026-01-01T00:00:00Z"}}
		]}}}}`
	server, paths, _ := newGitHubTagServer(t, []string{response})

	tags, err := newGitHubTagProvider(t, server.URL).ListTags(t.Context(), "acme", "app", "v*", time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	if len(tags) != 2 {
		t.Fatalf("got %d tags, want 2 (v* filter): %+v", len(tags), tags)
	}
	// The provider must not resolve dates with per-tag commit requests.
	if len(*paths) != 1 || (*paths)[0] != "/graphql" {
		t.Fatalf("requests = %v, want a single /graphql call", *paths)
	}
	if tags[0].Name != "v1.2.0" || tags[0].SHA != "aaa" {
		t.Fatalf("first tag = %+v, want v1.2.0/aaa", tags[0])
	}
	if want := time.Date(2026, 1, 3, 0, 0, 0, 0, time.UTC); !tags[0].CreatedAt.Equal(want) {
		t.Fatalf("first tag CreatedAt = %v, want %v", tags[0].CreatedAt, want)
	}
}

// The ref query is ordered newest-first by commit date so the cutoff can stop
// pagination, and is narrowed to the pattern's literal prefix.
func TestGitHubListTagsOrdersByCommitDateAndNarrowsPrefix(t *testing.T) {
	response := `{"data":{"repository":{"refs":{"pageInfo":{"hasNextPage":false},"nodes":[]}}}}`
	server, _, calls := newGitHubTagServer(t, []string{response})

	if _, err := newGitHubTagProvider(t, server.URL).ListTags(t.Context(), "acme", "app", "v*", time.Time{}); err != nil {
		t.Fatal(err)
	}
	if len(*calls) != 1 {
		t.Fatalf("got %d queries, want 1", len(*calls))
	}
	query := (*calls)[0].Query
	if !strings.Contains(query, "orderBy: {field: TAG_COMMIT_DATE, direction: DESC}") {
		t.Fatalf("query does not order by commit date:\n%s", query)
	}
	if got := (*calls)[0].Variables["query"]; got != "v" {
		t.Fatalf("graphql query variable = %v, want \"v\"", got)
	}

	// An empty pattern means every tag: the query variable is omitted so the
	// server applies no filter.
	server2, _, calls2 := newGitHubTagServer(t, []string{response})
	if _, err := newGitHubTagProvider(t, server2.URL).ListTags(t.Context(), "acme", "app", "", time.Time{}); err != nil {
		t.Fatal(err)
	}
	if got, ok := (*calls2)[0].Variables["query"]; ok {
		t.Fatalf("empty-pattern graphql query variable = %v, want it omitted", got)
	}
}

func TestGitHubListTagsPaginatesGraphQL(t *testing.T) {
	first := `{"data":{"repository":{"refs":{
		"pageInfo":{"hasNextPage":true,"endCursor":"cursor-1"},
		"nodes":[{"name":"v2.0.0","target":{"oid":"bbb","committedDate":"2026-02-01T00:00:00Z"}}]}}}}`
	second := `{"data":{"repository":{"refs":{
		"pageInfo":{"hasNextPage":false,"endCursor":""},
		"nodes":[{"name":"v1.0.0","target":{"oid":"aaa","committedDate":"2026-01-01T00:00:00Z"}}]}}}}`
	server, paths, calls := newGitHubTagServer(t, []string{first, second})

	tags, err := newGitHubTagProvider(t, server.URL).ListTags(t.Context(), "acme", "app", "v*", time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	if len(tags) != 2 {
		t.Fatalf("got %d tags, want 2 across pages", len(tags))
	}
	if len(*paths) != 2 {
		t.Fatalf("requests = %v, want two /graphql calls", *paths)
	}
	if cursor, ok := (*calls)[1].Variables["cursor"]; !ok || cursor != "cursor-1" {
		t.Fatalf("second query cursor = %v, want \"cursor-1\"", cursor)
	}
}

// A cutoff stops pagination at the first tag before it and returns that tag as
// the predecessor anchor, even when the server reports more pages.
func TestGitHubListTagsStopsAtCutoffAndKeepsAnchor(t *testing.T) {
	first := `{"data":{"repository":{"refs":{
		"pageInfo":{"hasNextPage":true,"endCursor":"cursor-1"},
		"nodes":[
			{"name":"v3.0.0","target":{"oid":"ccc","committedDate":"2026-03-01T00:00:00Z"}},
			{"name":"v2.0.0","target":{"oid":"bbb","committedDate":"2026-02-01T00:00:00Z"}},
			{"name":"v1.0.0","target":{"oid":"aaa","committedDate":"2026-01-01T00:00:00Z"}}
		]}}}}`
	server, paths, _ := newGitHubTagServer(t, []string{first})
	since := time.Date(2026, 1, 15, 0, 0, 0, 0, time.UTC)

	tags, err := newGitHubTagProvider(t, server.URL).ListTags(t.Context(), "acme", "app", "v*", since)
	if err != nil {
		t.Fatal(err)
	}
	if len(*paths) != 1 {
		t.Fatalf("requests = %v, want pagination to stop after the anchor", *paths)
	}
	if len(tags) != 3 {
		t.Fatalf("got %d tags, want 2 in-window plus 1 anchor: %+v", len(tags), tags)
	}
	if tags[0].Name != "v3.0.0" || tags[1].Name != "v2.0.0" || tags[2].Name != "v1.0.0" {
		t.Fatalf("tags = %+v, want v3.0.0, v2.0.0, anchor v1.0.0", tags)
	}
}

// An annotated tag's GraphQL target is the tag object; the provider descends to
// the wrapped commit for the SHA and date.
func TestGitHubListTagsAnnotatedTagUsesWrappedCommit(t *testing.T) {
	response := `{"data":{"repository":{"refs":{
		"pageInfo":{"hasNextPage":false},
		"nodes":[{"name":"v1.0.0","target":{
			"oid":"tag-object-sha",
			"target":{"oid":"commit-sha","committedDate":"2026-01-05T00:00:00Z"}
		}}]}}}}`
	server, _, _ := newGitHubTagServer(t, []string{response})

	tags, err := newGitHubTagProvider(t, server.URL).ListTags(t.Context(), "acme", "app", "", time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	if len(tags) != 1 {
		t.Fatalf("got %d tags, want 1", len(tags))
	}
	if tags[0].SHA != "commit-sha" {
		t.Fatalf("annotated tag SHA = %q, want the wrapped commit", tags[0].SHA)
	}
	if want := time.Date(2026, 1, 5, 0, 0, 0, 0, time.UTC); !tags[0].CreatedAt.Equal(want) {
		t.Fatalf("annotated tag CreatedAt = %v, want %v", tags[0].CreatedAt, want)
	}
}

func TestGitHubListTagsGraphQLError(t *testing.T) {
	server, _, _ := newGitHubTagServer(t, []string{`{"data":{},"errors":[{"message":"rate limited"}]}`})

	_, err := newGitHubTagProvider(t, server.URL).ListTags(t.Context(), "acme", "app", "", time.Time{})
	if err == nil || !strings.Contains(err.Error(), "rate limited") {
		t.Fatalf("err = %v, want graphql error surfaced", err)
	}
}
