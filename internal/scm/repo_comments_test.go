//go:build test

package scm

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"windshift/internal/models"
)

// newGitHubRepoCommentProvider builds a GitHub provider pointed at a test
// server and asserts the repository-comment capability the sync path relies on.
func newGitHubRepoCommentProvider(t *testing.T, baseURL string) RepositoryCommentProvider {
	t.Helper()
	provider, err := NewGitHubProvider(ProviderConfig{
		ProviderType:        models.SCMProviderTypeGitHub,
		AuthMethod:          models.SCMAuthMethodPAT,
		BaseURL:             baseURL,
		PersonalAccessToken: "pat",
	})
	if err != nil {
		t.Fatalf("NewGitHubProvider: %v", err)
	}
	repoComments, ok := interface{}(provider).(RepositoryCommentProvider)
	if !ok {
		t.Fatal("GitHubProvider does not satisfy RepositoryCommentProvider")
	}
	return repoComments
}

// newGiteaRepoCommentProvider mirrors newGiteaCommentProvider for the
// repository-level comment surface.
func newGiteaRepoCommentProvider(t *testing.T, baseURL string) RepositoryCommentProvider {
	t.Helper()
	provider, err := NewGiteaProvider(ProviderConfig{
		ProviderType:        models.SCMProviderTypeGitea,
		AuthMethod:          models.SCMAuthMethodPAT,
		BaseURL:             baseURL,
		PersonalAccessToken: "pat",
	})
	if err != nil {
		t.Fatalf("NewGiteaProvider: %v", err)
	}
	repoComments, ok := interface{}(provider).(RepositoryCommentProvider)
	if !ok {
		t.Fatal("GiteaProvider does not satisfy RepositoryCommentProvider")
	}
	return repoComments
}

// TestGitHubListRepoCommentsPage_FollowsLinkAndDerivesIssueNumber covers the
// GitHub shape: repository comments carry only issue_url, and Link headers
// decide whether another page exists.
func TestGitHubListRepoCommentsPage_FollowsLinkAndDerivesIssueNumber(t *testing.T) {
	since := time.Date(2026, 2, 3, 4, 5, 6, 0, time.UTC)
	var pages []string

	mux := http.NewServeMux()
	mux.HandleFunc("/repos/acme/widget/issues/comments", func(w http.ResponseWriter, r *http.Request) {
		if got := r.URL.Query().Get("since"); got != since.Format(time.RFC3339) {
			t.Errorf("since = %q, want %q", got, since.Format(time.RFC3339))
		}
		page := r.URL.Query().Get("page")
		pages = append(pages, page)
		w.Header().Set("Content-Type", "application/json")
		switch page {
		case "1":
			w.Header().Set("Link", `<https://api.github.test/repos/acme/widget/issues/comments?page=2>; rel="next", <https://api.github.test/repos/acme/widget/issues/comments?page=2>; rel="last"`)
			_ = json.NewEncoder(w).Encode([]map[string]any{
				{"id": 101, "body": "first", "issue_url": "https://api.github.test/repos/acme/widget/issues/7",
					"user": map[string]any{"id": 9, "login": "alice"}},
			})
		case "2":
			_ = json.NewEncoder(w).Encode([]map[string]any{
				{"id": 102, "body": "second", "issue_url": "https://api.github.test/repos/acme/widget/issues/8",
					"user": map[string]any{"id": 10, "login": "bob"}},
			})
		default:
			t.Errorf("unexpected page %q", page)
			_ = json.NewEncoder(w).Encode([]map[string]any{})
		}
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	provider := newGitHubRepoCommentProvider(t, srv.URL)
	first, info, err := provider.ListRepoCommentsPage(context.Background(), "acme", "widget", &since, 1, 100)
	if err != nil {
		t.Fatalf("page 1: %v", err)
	}
	if !info.HasNext || info.Remaining == nil || *info.Remaining != 1 {
		t.Fatalf("expected one more page from Link, got %+v", info)
	}
	if len(first) != 1 || first[0].IssueNumber != 7 || first[0].Comment.ID != 101 {
		t.Fatalf("page 1 = %+v, want comment 101 on issue 7", first)
	}
	if first[0].Comment.User.Username != "alice" {
		t.Fatalf("page 1 user = %+v, want alice", first[0].Comment.User)
	}

	second, info, err := provider.ListRepoCommentsPage(context.Background(), "acme", "widget", &since, 2, 100)
	if err != nil {
		t.Fatalf("page 2: %v", err)
	}
	if info.HasNext {
		t.Fatal("page 2 hasNext = true, want false without a next Link")
	}
	if len(second) != 1 || second[0].IssueNumber != 8 || second[0].Comment.ID != 102 {
		t.Fatalf("page 2 = %+v, want comment 102 on issue 8", second)
	}
	if len(pages) != 2 || pages[0] != "1" || pages[1] != "2" {
		t.Fatalf("requested pages = %v, want [1 2]", pages)
	}
}

// TestGitHubListRepoCommentsPage_ShortPageWithoutLinkStops locks in the
// fallback when a GitHub-compatible server omits pagination headers.
func TestGitHubListRepoCommentsPage_ShortPageWithoutLinkStops(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/repos/acme/widget/issues/comments", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode([]map[string]any{
			{"id": 201, "body": "only", "issue_url": "https://api.github.test/repos/acme/widget/issues/3"},
		})
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	rows, info, err := newGitHubRepoCommentProvider(t, srv.URL).
		ListRepoCommentsPage(context.Background(), "acme", "widget", nil, 1, 100)
	if err != nil {
		t.Fatalf("ListRepoCommentsPage: %v", err)
	}
	if info.HasNext {
		t.Fatal("hasNext = true for a short page without a Link header")
	}
	if len(rows) != 1 || rows[0].IssueNumber != 3 {
		t.Fatalf("rows = %+v, want one comment on issue 3", rows)
	}
}

// TestGiteaListRepoCommentsPage_UsesTotalCount covers Forgejo's shape: the
// payload identifies the issue by issue_url and pagination is announced only by
// X-Total-Count. A short final page may cost one empty request, never a missed
// row.
func TestGiteaListRepoCommentsPage_UsesTotalCount(t *testing.T) {
	since := time.Date(2026, 2, 3, 4, 5, 6, 0, time.UTC)
	var pages []string

	mux := http.NewServeMux()
	mux.HandleFunc("/api/v1/repos/acme/widget/issues/comments", func(w http.ResponseWriter, r *http.Request) {
		if got := r.URL.Query().Get("since"); got != since.Format(time.RFC3339) {
			t.Errorf("since = %q, want %q", got, since.Format(time.RFC3339))
		}
		if got := r.URL.Query().Get("limit"); got != "50" {
			t.Errorf("limit = %q, want the provider cap 50", got)
		}
		page := r.URL.Query().Get("page")
		pages = append(pages, page)
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("X-Total-Count", "2")
		switch page {
		case "1":
			_ = json.NewEncoder(w).Encode([]map[string]any{
				{"id": 301, "body": "first", "issue_url": "https://forgejo.test/acme/widget/issues/4",
					"user": map[string]any{"id": 9, "login": "alice"}},
				{"id": 302, "body": "second", "issue_url": "https://forgejo.test/acme/widget/issues/5",
					"user": map[string]any{"id": 10, "login": "bob"}},
			})
		default:
			_ = json.NewEncoder(w).Encode([]map[string]any{})
		}
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	provider := newGiteaRepoCommentProvider(t, srv.URL)
	rows, info, err := provider.ListRepoCommentsPage(context.Background(), "acme", "widget", &since, 1, 100)
	if err != nil {
		t.Fatalf("ListRepoCommentsPage: %v", err)
	}
	if info.HasNext {
		t.Fatal("hasNext = true after the total row count was satisfied")
	}
	if len(rows) != 2 {
		t.Fatalf("rows = %d, want 2", len(rows))
	}
	if rows[0].IssueNumber != 4 || rows[1].IssueNumber != 5 {
		t.Fatalf("issue numbers = %d,%d, want 4,5", rows[0].IssueNumber, rows[1].IssueNumber)
	}
	if rows[0].Comment.User.Username != "alice" || rows[1].Comment.User.Username != "bob" {
		t.Fatalf("users = %q,%q, want alice,bob", rows[0].Comment.User.Username, rows[1].Comment.User.Username)
	}
	if len(pages) != 1 {
		t.Fatalf("requested pages = %v, want one page", pages)
	}
}

// TestGiteaListRepoCommentsPage_TotalCountRequestsNextPage covers the true
// branch of the X-Total-Count check and the one extra empty request a short
// final page can cost.
func TestGiteaListRepoCommentsPage_TotalCountRequestsNextPage(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/api/v1/repos/acme/widget/issues/comments", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("X-Total-Count", "3")
		switch r.URL.Query().Get("page") {
		case "1":
			_ = json.NewEncoder(w).Encode([]map[string]any{
				{"id": 401, "body": "first", "issue_url": "https://forgejo.test/acme/widget/issues/4"},
				{"id": 402, "body": "second", "issue_url": "https://forgejo.test/acme/widget/issues/5"},
			})
		case "2":
			_ = json.NewEncoder(w).Encode([]map[string]any{
				{"id": 403, "body": "third", "issue_url": "https://forgejo.test/acme/widget/issues/6"},
			})
		default:
			_ = json.NewEncoder(w).Encode([]map[string]any{})
		}
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	provider := newGiteaRepoCommentProvider(t, srv.URL)
	pages := []struct {
		page    int
		rows    int
		hasNext bool
	}{{1, 2, true}, {2, 1, true}, {3, 0, false}}
	for _, want := range pages {
		rows, info, err := provider.ListRepoCommentsPage(context.Background(), "acme", "widget", nil, want.page, 100)
		if err != nil {
			t.Fatalf("page %d: %v", want.page, err)
		}
		if len(rows) != want.rows || info.HasNext != want.hasNext {
			t.Fatalf("page %d = (%d rows, hasNext %v), want (%d, %v)", want.page, len(rows), info.HasNext, want.rows, want.hasNext)
		}
	}
}

// TestIssueNumberFromURL covers both provider URL shapes and rejects URLs that
// are not issue URLs.
func TestIssueNumberFromURL(t *testing.T) {
	cases := []struct {
		url  string
		want int
		ok   bool
	}{
		{"https://api.github.com/repos/acme/widget/issues/123", 123, true},
		{"https://registry.realigned.tech/realigned/wi2584/issues/7", 7, true},
		{"https://host/repos/acme/widget/issues/9/", 9, true},
		{"https://host/repos/acme/widget/pulls/9", 0, false},
		{"https://host/repos/acme/widget/issues/nope", 0, false},
		{"", 0, false},
	}
	for _, tc := range cases {
		got, ok := issueNumberFromURL(tc.url)
		if got != tc.want || ok != tc.ok {
			t.Errorf("issueNumberFromURL(%q) = (%d,%v), want (%d,%v)", tc.url, got, ok, tc.want, tc.ok)
		}
	}
}

// TestGiteaListRepoCommentsPage_SkipsPullRequestComments covers Forgejo's PR
// conversation rows: they carry an empty issue_url and a pull_request_url. A
// PR-only first page must not fail the read and must still page using the raw
// row count.
func TestGiteaListRepoCommentsPage_SkipsPullRequestComments(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/api/v1/repos/acme/widget/issues/comments", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("X-Total-Count", "2")
		switch r.URL.Query().Get("page") {
		case "1":
			_ = json.NewEncoder(w).Encode([]map[string]any{
				{"id": 501, "body": "pr conversation", "issue_url": "", "pull_request_url": "https://forgejo.test/acme/widget/pulls/7"},
			})
		case "2":
			_ = json.NewEncoder(w).Encode([]map[string]any{
				{"id": 502, "body": "issue comment", "issue_url": "https://forgejo.test/acme/widget/issues/8"},
			})
		default:
			_ = json.NewEncoder(w).Encode([]map[string]any{})
		}
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	provider := newGiteaRepoCommentProvider(t, srv.URL)
	rows, info, err := provider.ListRepoCommentsPage(context.Background(), "acme", "widget", nil, 1, 100)
	if err != nil {
		t.Fatalf("PR-only page: %v", err)
	}
	if len(rows) != 0 || !info.HasNext {
		t.Fatalf("PR-only page = (%d rows, hasNext %v), want (0, true)", len(rows), info.HasNext)
	}

	rows, info, err = provider.ListRepoCommentsPage(context.Background(), "acme", "widget", nil, 2, 100)
	if err != nil {
		t.Fatalf("issue page: %v", err)
	}
	if len(rows) != 1 || rows[0].IssueNumber != 8 || rows[0].Comment.ID != 502 {
		t.Fatalf("issue page = %+v, want comment 502 on issue 8", rows)
	}
	if info.HasNext {
		t.Fatal("issue page hasNext = true after the total was satisfied")
	}
}
