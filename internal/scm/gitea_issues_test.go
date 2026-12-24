//go:build test

package scm

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"windshift/internal/models"
)

func newGiteaIssueProvider(t *testing.T, baseURL string) (IssueProvider, *GiteaProvider) {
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
	issueProvider, ok := interface{}(provider).(IssueProvider)
	if !ok {
		t.Fatal("GiteaProvider does not satisfy IssueProvider — Forgejo issue sync cannot run")
	}
	return issueProvider, provider
}

// TestGiteaProvider_IssueAndWebhookSurfaces locks in the interface assertions
// that make Forgejo issue sync and managed hooks reachable at all.
func TestGiteaProvider_IssueAndWebhookSurfaces(t *testing.T) {
	provider, err := NewGiteaProvider(ProviderConfig{
		ProviderType:        models.SCMProviderTypeGitea,
		AuthMethod:          models.SCMAuthMethodPAT,
		BaseURL:             "https://forgejo.example.com",
		PersonalAccessToken: "pat",
	})
	if err != nil {
		t.Fatalf("NewGiteaProvider: %v", err)
	}
	if _, ok := interface{}(provider).(IssueProvider); !ok {
		t.Fatal("GiteaProvider must implement IssueProvider")
	}
	if _, ok := interface{}(provider).(PaginatedIssueProvider); !ok {
		t.Fatal("GiteaProvider must implement PaginatedIssueProvider")
	}
	if _, ok := interface{}(provider).(WebhookUpdater); !ok {
		t.Fatal("GiteaProvider must implement WebhookUpdater")
	}
	if _, ok := interface{}(provider).(WebhookGetter); !ok {
		t.Fatal("GiteaProvider must implement WebhookGetter")
	}
	if name := provider.ProviderDisplayName(); name != "Forgejo" {
		t.Fatalf("ProviderDisplayName = %q, want Forgejo", name)
	}
}

// TestGiteaProviderDisplayName_DetectsForgejoByVersionEndpoint covers a Forgejo
// host whose hostname does not contain "forgejo": the Forgejo-only version
// endpoint decides so synced comments are attributed correctly.
func TestGiteaProviderDisplayName_DetectsForgejoByVersionEndpoint(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/api/forgejo/v1/version", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]string{"version": "15.0.2+gitea-1.22.0"})
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	provider, err := NewGiteaProvider(ProviderConfig{
		ProviderType:        models.SCMProviderTypeGitea,
		AuthMethod:          models.SCMAuthMethodPAT,
		BaseURL:             srv.URL,
		PersonalAccessToken: "pat",
	})
	if err != nil {
		t.Fatalf("NewGiteaProvider: %v", err)
	}
	if name := provider.ProviderDisplayName(); name != "Forgejo" {
		t.Fatalf("ProviderDisplayName = %q, want Forgejo", name)
	}
}

func TestGiteaProviderDisplayName_FallsBackToGitea(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/api/forgejo/v1/version", func(w http.ResponseWriter, _ *http.Request) {
		http.NotFound(w, nil)
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	provider, err := NewGiteaProvider(ProviderConfig{
		ProviderType:        models.SCMProviderTypeGitea,
		AuthMethod:          models.SCMAuthMethodPAT,
		BaseURL:             srv.URL,
		PersonalAccessToken: "pat",
	})
	if err != nil {
		t.Fatalf("NewGiteaProvider: %v", err)
	}
	if name := provider.ProviderDisplayName(); name != "Gitea" {
		t.Fatalf("ProviderDisplayName = %q, want Gitea", name)
	}
}

func TestGiteaListIssuesPage_SendsIssueFilterAndCappedLimit(t *testing.T) {
	var pageOneQuery map[string][]string

	mux := http.NewServeMux()
	mux.HandleFunc("/api/v1/repos/acme/widget/issues", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("page") == "1" {
			pageOneQuery = r.URL.Query()
			out := make([]map[string]any, 0, 50)
			for i := 1; i <= 50; i++ {
				row := map[string]any{
					"id": i, "number": i, "title": "issue", "state": "open",
					"updated_at": "2026-01-02T03:04:05Z",
					"user":       map[string]any{"id": 1, "login": "alice"},
				}
				if i == 10 {
					// Forgejo can return PRs despite type=issues; the adapter
					// filters them defensively.
					row["pull_request"] = map[string]any{"url": "https://forgejo.example.com/acme/widget/pulls/10"}
				}
				out = append(out, row)
			}
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(out)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode([]map[string]any{
			{"id": 100, "number": 100, "title": "second page", "state": "closed", "updated_at": "2026-01-02T03:05:00Z"},
		})
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	provider, _ := newGiteaIssueProvider(t, srv.URL)
	since := time.Date(2026, 1, 2, 3, 4, 5, 0, time.FixedZone("CET", 3600))
	issues, info, err := provider.(PaginatedIssueProvider).ListIssuesPage(context.Background(), "acme", "widget", ListIssueOptions{
		State:   "all",
		Since:   &since,
		PerPage: 100,
		Page:    1,
	})
	if err != nil {
		t.Fatalf("ListIssuesPage: %v", err)
	}
	if !info.HasNext {
		t.Fatal("hasNext = false, want true when a full raw page is returned")
	}
	if len(issues) != 49 {
		t.Fatalf("len(issues) = %d, want 49 after filtering the PR row", len(issues))
	}
	for _, issue := range issues {
		if issue.IsPullRequest {
			t.Fatalf("issue #%d leaked a pull request into the issue stream", issue.Number)
		}
	}

	if got := pageOneQuery["type"]; len(got) != 1 || got[0] != "issues" {
		t.Fatalf("type query = %v, want [issues]", got)
	}
	if got := pageOneQuery["state"]; len(got) != 1 || got[0] != "all" {
		t.Fatalf("state query = %v, want [all]", got)
	}
	if got := pageOneQuery["limit"]; len(got) != 1 || got[0] != "50" {
		t.Fatalf("limit query = %v, want [50] (MAX_RESPONSE_ITEMS cap)", got)
	}
	if got := pageOneQuery["since"]; len(got) != 1 || got[0] != "2026-01-02T02:04:05Z" {
		t.Fatalf("since query = %v, want the UTC-normalized cutoff", got)
	}

	page, next, err := provider.(PaginatedIssueProvider).ListIssuesPage(context.Background(), "acme", "widget", ListIssueOptions{
		State: "all", PerPage: 100, Page: 2,
	})
	if err != nil {
		t.Fatalf("ListIssuesPage page 2: %v", err)
	}
	if next.HasNext {
		t.Fatal("hasNext = true on a short page")
	}
	if len(page) != 1 || page[0].Number != 100 {
		t.Fatalf("unexpected second page: %+v", page)
	}
}

func TestGiteaGetIssue_MapsLabelsAssigneesAndMilestone(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/api/v1/repos/acme/widget/issues/7", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"id": 700, "number": 7, "title": "Bug", "body": "- [ ] task", "state": "closed",
			"html_url": "https://forgejo.example.com/acme/widget/issues/7",
			"user":     map[string]any{"id": 1, "login": "alice", "full_name": "Alice"},
			"labels": []map[string]any{
				{"id": 3, "name": "bug", "color": "ff0000"},
			},
			"assignees":  []map[string]any{{"id": 2, "login": "bob"}},
			"milestone":  map[string]any{"id": 41, "title": "v1", "state": "open"},
			"created_at": "2026-01-01T00:00:00Z",
			"updated_at": "2026-01-02T00:00:00Z",
			"closed_at":  "2026-01-02T01:00:00Z",
		})
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	provider, _ := newGiteaIssueProvider(t, srv.URL)
	issue, err := provider.GetIssue(context.Background(), "acme", "widget", 7)
	if err != nil {
		t.Fatalf("GetIssue: %v", err)
	}
	if issue.ID != 700 || issue.Number != 7 || issue.State != "closed" {
		t.Fatalf("unexpected identity/state: %+v", issue)
	}
	if issue.IsPullRequest {
		t.Fatal("plain issue flagged as a pull request")
	}
	if len(issue.Labels) != 1 || issue.Labels[0].Name != "bug" || issue.Labels[0].ID != 3 {
		t.Fatalf("unexpected labels: %+v", issue.Labels)
	}
	if len(issue.Assignees) != 1 || issue.Assignees[0].Username != "bob" {
		t.Fatalf("unexpected assignees: %+v", issue.Assignees)
	}
	if issue.Milestone == nil || issue.Milestone.ID != 41 || issue.Milestone.Title != "v1" {
		t.Fatalf("unexpected milestone: %+v", issue.Milestone)
	}
	// Forgejo has no milestone number; the repo-unique ID is the mapping key.
	if issue.Milestone.Number != 41 {
		t.Fatalf("milestone number = %d, want the milestone ID 41", issue.Milestone.Number)
	}
}

func TestGiteaGetIssue_FlagsPullRequests(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/api/v1/repos/acme/widget/issues/9", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"id": 900, "number": 9, "title": "PR", "state": "open",
			"pull_request": map[string]any{"url": "https://forgejo.example.com/acme/widget/pulls/9"},
		})
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	provider, _ := newGiteaIssueProvider(t, srv.URL)
	issue, err := provider.GetIssue(context.Background(), "acme", "widget", 9)
	if err != nil {
		t.Fatalf("GetIssue: %v", err)
	}
	if !issue.IsPullRequest {
		t.Fatal("PR response not flagged; issue sync would import a pull request")
	}
}

func TestGiteaUpdateIssue_ResolvesLabelsAndReplacesThem(t *testing.T) {
	var patchBody map[string]any
	var labelBody map[string]any
	labelCalls := 0

	mux := http.NewServeMux()
	mux.HandleFunc("/api/v1/repos/acme/widget/labels", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode([]map[string]any{
			{"id": 5, "name": "bug", "color": "ff0000"},
			{"id": 6, "name": "docs", "color": "00ff00"},
		})
	})
	mux.HandleFunc("/api/v1/repos/acme/widget/issues/7/labels", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPut {
			t.Errorf("label method = %s, want PUT", r.Method)
		}
		labelCalls++
		raw, _ := io.ReadAll(r.Body)
		if err := json.Unmarshal(raw, &labelBody); err != nil {
			t.Errorf("decode label body: %v", err)
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode([]map[string]any{{"id": 5, "name": "bug"}})
	})
	mux.HandleFunc("/api/v1/repos/acme/widget/issues/7", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.Method {
		case http.MethodPatch:
			raw, _ := io.ReadAll(r.Body)
			if err := json.Unmarshal(raw, &patchBody); err != nil {
				t.Errorf("decode patch body: %v", err)
			}
			w.WriteHeader(http.StatusCreated)
			_ = json.NewEncoder(w).Encode(map[string]any{"id": 700, "number": 7, "state": "closed"})
		case http.MethodGet:
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id": 700, "number": 7, "state": "closed",
				"labels": []map[string]any{{"id": 5, "name": "bug", "color": "ff0000"}},
			})
		default:
			t.Errorf("unexpected method %s", r.Method)
		}
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	provider, _ := newGiteaIssueProvider(t, srv.URL)
	state := "closed"
	issue, err := provider.UpdateIssue(context.Background(), "acme", "widget", 7, UpdateIssueOptions{
		State:     &state,
		Labels:    []string{"bug", "docs"},
		Assignees: []string{"bob"},
	})
	if err != nil {
		t.Fatalf("UpdateIssue: %v", err)
	}
	if issue.State != "closed" {
		t.Fatalf("returned state = %q, want closed", issue.State)
	}
	if got := patchBody["state"]; got != "closed" {
		t.Fatalf("patch state = %v, want closed", got)
	}
	if _, present := patchBody["labels"]; present {
		t.Fatalf("issue PATCH must not carry labels; Gitea ignores them: %v", patchBody)
	}
	assignees, _ := patchBody["assignees"].([]any)
	if len(assignees) != 1 || assignees[0] != "bob" {
		t.Fatalf("patch assignees = %v, want [bob]", patchBody["assignees"])
	}

	// Forgejo replaces labels through the dedicated endpoint, so both resolved
	// IDs must arrive there.
	if labelCalls != 1 {
		t.Fatalf("label replacement calls = %d, want 1", labelCalls)
	}
	labels, _ := labelBody["labels"].([]any)
	if len(labels) != 2 || labels[0].(float64) != 5 || labels[1].(float64) != 6 {
		t.Fatalf("label replacement = %v, want [5 6]", labelBody["labels"])
	}
}

func TestGiteaUpdateIssue_ClearsLabelsWithEmptyList(t *testing.T) {
	var labelBody map[string]any
	var labelCalls int

	mux := http.NewServeMux()
	mux.HandleFunc("/api/v1/repos/acme/widget/labels", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode([]map[string]any{})
	})
	mux.HandleFunc("/api/v1/repos/acme/widget/issues/8/labels", func(w http.ResponseWriter, r *http.Request) {
		labelCalls++
		raw, _ := io.ReadAll(r.Body)
		if err := json.Unmarshal(raw, &labelBody); err != nil {
			t.Errorf("decode label body: %v", err)
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode([]map[string]any{})
	})
	mux.HandleFunc("/api/v1/repos/acme/widget/issues/8", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Method == http.MethodPatch {
			w.WriteHeader(http.StatusCreated)
			_ = json.NewEncoder(w).Encode(map[string]any{"id": 800, "number": 8, "state": "open"})
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"id": 800, "number": 8, "state": "open"})
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	provider, _ := newGiteaIssueProvider(t, srv.URL)
	if _, err := provider.UpdateIssue(context.Background(), "acme", "widget", 8, UpdateIssueOptions{
		Labels: []string{},
	}); err != nil {
		t.Fatalf("UpdateIssue: %v", err)
	}
	if labelCalls != 1 {
		t.Fatalf("label replacement calls = %d, want 1", labelCalls)
	}
	labels, ok := labelBody["labels"].([]any)
	if !ok || len(labels) != 0 {
		t.Fatalf("label replacement = %v, want an explicit empty list", labelBody["labels"])
	}
}

func TestGiteaListRepoLabelsAndMilestones_Paginate(t *testing.T) {
	labelPages := 0
	milestonePages := 0

	mux := http.NewServeMux()
	mux.HandleFunc("/api/v1/repos/acme/widget/labels", func(w http.ResponseWriter, r *http.Request) {
		labelPages++
		var out []map[string]any
		count := 50
		if r.URL.Query().Get("page") == "2" {
			count = 1
		}
		for i := 0; i < count; i++ {
			out = append(out, map[string]any{"id": labelPages*1000 + i, "name": "label"})
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(out)
	})
	mux.HandleFunc("/api/v1/repos/acme/widget/milestones", func(w http.ResponseWriter, r *http.Request) {
		milestonePages++
		if r.URL.Query().Get("state") != "all" {
			t.Errorf("milestone state = %q, want all", r.URL.Query().Get("state"))
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode([]map[string]any{{"id": 77, "title": "v1", "state": "open"}})
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	provider, _ := newGiteaIssueProvider(t, srv.URL)
	labels, err := provider.ListRepoLabels(context.Background(), "acme", "widget")
	if err != nil {
		t.Fatalf("ListRepoLabels: %v", err)
	}
	if len(labels) != 51 || labelPages != 2 {
		t.Fatalf("labels = %d over %d pages, want 51 over 2", len(labels), labelPages)
	}

	milestones, err := provider.ListRepoMilestones(context.Background(), "acme", "widget")
	if err != nil {
		t.Fatalf("ListRepoMilestones: %v", err)
	}
	if len(milestones) != 1 || milestones[0].ID != 77 || milestones[0].Number != 77 {
		t.Fatalf("unexpected milestones: %+v", milestones)
	}
}

func TestGiteaWebhook_Lifecycle(t *testing.T) {
	var patchBody map[string]any

	mux := http.NewServeMux()
	mux.HandleFunc("/api/v1/repos/acme/widget/hooks", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			t.Errorf("create method = %s", r.Method)
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"id": 77, "type": "gitea", "active": true,
			"events": []string{"issues", "issue_comment"},
			"config": map[string]any{"url": "https://windshift.example.com/api/scm/webhooks/gitea/key", "content_type": "json"},
		})
	})
	mux.HandleFunc("/api/v1/repos/acme/widget/hooks/77", func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet:
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id": 77, "active": true, "events": []string{"issues", "issue_comment", "workflow_job"},
				"config": map[string]any{"url": "https://windshift.example.com/api/scm/webhooks/gitea/key"},
			})
		case http.MethodPatch:
			raw, _ := io.ReadAll(r.Body)
			if err := json.Unmarshal(raw, &patchBody); err != nil {
				t.Errorf("decode patch: %v", err)
			}
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{"id": 77})
		case http.MethodDelete:
			w.WriteHeader(http.StatusNoContent)
		default:
			t.Errorf("unexpected method %s", r.Method)
		}
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	provider, _ := newGiteaIssueProvider(t, srv.URL)
	registration, err := provider.RegisterWebhook(context.Background(), "acme", "widget", WebhookOptions{
		URL:    "https://windshift.example.com/api/scm/webhooks/gitea/key",
		Secret: "s3cret",
		Events: []string{"issues", "issue_comment"},
	})
	if err != nil {
		t.Fatalf("RegisterWebhook: %v", err)
	}
	if registration.ID != "77" {
		t.Fatalf("registration id = %q, want 77", registration.ID)
	}

	getter, ok := interface{}(provider).(WebhookGetter)
	if !ok {
		t.Fatal("provider does not implement WebhookGetter")
	}
	existing, err := getter.GetWebhook(context.Background(), "acme", "widget", "77")
	if err != nil {
		t.Fatalf("GetWebhook: %v", err)
	}
	if len(existing.Events) != 3 {
		t.Fatalf("events = %v, want the remote list", existing.Events)
	}

	updater, ok := interface{}(provider).(WebhookUpdater)
	if !ok {
		t.Fatal("provider does not implement WebhookUpdater")
	}
	if err := updater.UpdateWebhook(context.Background(), "acme", "widget", "77", WebhookOptions{
		URL:    "https://windshift.example.com/api/scm/webhooks/gitea/key2",
		Secret: "rotated",
		Events: []string{"push", "issues", "issue_comment"},
	}); err != nil {
		t.Fatalf("UpdateWebhook: %v", err)
	}
	config, _ := patchBody["config"].(map[string]any)
	if config["secret"] != "rotated" {
		t.Fatalf("patch secret = %v, want rotated", config["secret"])
	}
	if config["url"] != "https://windshift.example.com/api/scm/webhooks/gitea/key2" {
		t.Fatalf("patch url = %v", config["url"])
	}
	events, _ := patchBody["events"].([]any)
	if len(events) != 3 {
		t.Fatalf("patch events = %v", patchBody["events"])
	}

	if err := provider.DeleteWebhook(context.Background(), "acme", "widget", "77"); err != nil {
		t.Fatalf("DeleteWebhook: %v", err)
	}
}

// TestGiteaListIssuesPage_FollowsLinkHeaderWhenServerCapsPage covers a
// deployment whose MAX_RESPONSE_ITEMS is below the requested limit: a short
// page with rel="next" must still advance, and a Link header without next is
// authoritative.
func TestGiteaListIssuesPage_FollowsLinkHeaderWhenServerCapsPage(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/api/v1/repos/acme/widget/issues", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Query().Get("page") == "1" {
			w.Header().Set("Link", `<http://forgejo.example.com/api/v1/repos/acme/widget/issues?page=2>; rel="next", <http://forgejo.example.com/api/v1/repos/acme/widget/issues?page=1>; rel="first"`)
			out := make([]map[string]any, 0, 20)
			for i := 1; i <= 20; i++ {
				out = append(out, map[string]any{"id": i, "number": i, "title": "issue", "state": "open"})
			}
			_ = json.NewEncoder(w).Encode(out)
			return
		}
		w.Header().Set("Link", `<http://forgejo.example.com/api/v1/repos/acme/widget/issues?page=1>; rel="prev"`)
		_ = json.NewEncoder(w).Encode([]map[string]any{{"id": 21, "number": 21, "title": "last", "state": "open"}})
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	provider, _ := newGiteaIssueProvider(t, srv.URL)
	_, info, err := provider.(PaginatedIssueProvider).ListIssuesPage(context.Background(), "acme", "widget", ListIssueOptions{
		State: "all", PerPage: 50, Page: 1,
	})
	if err != nil {
		t.Fatalf("ListIssuesPage: %v", err)
	}
	if !info.HasNext {
		t.Fatal("hasNext = false for a capped page that advertises rel=next; older issues would be skipped")
	}

	page, next, err := provider.(PaginatedIssueProvider).ListIssuesPage(context.Background(), "acme", "widget", ListIssueOptions{
		State: "all", PerPage: 50, Page: 2,
	})
	if err != nil {
		t.Fatalf("ListIssuesPage page 2: %v", err)
	}
	if next.HasNext {
		t.Fatal("hasNext = true for a Link header with only rel=prev")
	}
	if len(page) != 1 {
		t.Fatalf("page 2 issues = %d, want 1", len(page))
	}
}

// TestGiteaListRepoLabels_FollowsLinkHeader verifies the label and milestone
// pagination loops do not rely on a full page either.
func TestGiteaListRepoLabels_FollowsLinkHeader(t *testing.T) {
	var pages []string
	mux := http.NewServeMux()
	mux.HandleFunc("/api/v1/repos/acme/widget/labels", func(w http.ResponseWriter, r *http.Request) {
		page := r.URL.Query().Get("page")
		pages = append(pages, page)
		w.Header().Set("Content-Type", "application/json")
		switch page {
		case "1":
			w.Header().Set("Link", `<http://forgejo.example.com/api/v1/repos/acme/widget/labels?page=2>; rel="next"`)
			_ = json.NewEncoder(w).Encode([]map[string]any{{"id": 1, "name": "bug"}})
		case "2":
			_ = json.NewEncoder(w).Encode([]map[string]any{{"id": 2, "name": "docs"}})
		default:
			t.Errorf("unexpected page %q", page)
			_ = json.NewEncoder(w).Encode([]map[string]any{})
		}
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	provider, _ := newGiteaIssueProvider(t, srv.URL)
	labels, err := provider.ListRepoLabels(context.Background(), "acme", "widget")
	if err != nil {
		t.Fatalf("ListRepoLabels: %v", err)
	}
	if len(labels) != 2 || len(pages) != 2 {
		t.Fatalf("labels = %d over pages %v, want 2 over two pages", len(labels), pages)
	}
}

// TestGiteaUpdateIssue_UnknownLabelFailsClosed ensures a typo cannot clear an
// issue's labels now that the adapter replaces the whole set.
func TestGiteaUpdateIssue_UnknownLabelFailsClosed(t *testing.T) {
	var writes int
	mux := http.NewServeMux()
	mux.HandleFunc("/api/v1/repos/acme/widget/labels", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode([]map[string]any{{"id": 5, "name": "bug"}})
	})
	mux.HandleFunc("/api/v1/repos/acme/widget/issues/9", func(w http.ResponseWriter, _ *http.Request) {
		writes++
		w.WriteHeader(http.StatusCreated)
		_ = json.NewEncoder(w).Encode(map[string]any{"id": 900, "number": 9})
	})
	mux.HandleFunc("/api/v1/repos/acme/widget/issues/9/labels", func(w http.ResponseWriter, _ *http.Request) {
		writes++
		_ = json.NewEncoder(w).Encode([]map[string]any{})
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	provider, _ := newGiteaIssueProvider(t, srv.URL)
	_, err := provider.UpdateIssue(context.Background(), "acme", "widget", 9, UpdateIssueOptions{
		Labels: []string{"typo"},
	})
	if err == nil {
		t.Fatal("UpdateIssue accepted an unknown label")
	}
	if writes != 0 {
		t.Fatalf("label resolution failure still issued %d write(s)", writes)
	}
}

// TestGiteaListIssueComments_StopsAtReportedTotal covers Forgejo ignoring
// page/limit on the per-issue comment endpoint. A 50-comment thread must
// complete with one request instead of looping on the same page.
func TestGiteaListIssueComments_StopsAtReportedTotal(t *testing.T) {
	requests := 0
	mux := http.NewServeMux()
	mux.HandleFunc("/api/v1/repos/acme/widget/issues/7/comments", func(w http.ResponseWriter, _ *http.Request) {
		requests++
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("X-Total-Count", "50")
		out := make([]map[string]any, 0, 50)
		for i := 1; i <= 50; i++ {
			out = append(out, map[string]any{"id": i, "body": "comment", "user": map[string]any{"id": 1, "login": "alice"}})
		}
		_ = json.NewEncoder(w).Encode(out)
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	provider, _ := newGiteaIssueProvider(t, srv.URL)
	comments, err := provider.ListIssueComments(context.Background(), "acme", "widget", 7)
	if err != nil {
		t.Fatalf("ListIssueComments: %v", err)
	}
	if len(comments) != 50 {
		t.Fatalf("comments = %d, want 50", len(comments))
	}
	if requests != 1 {
		t.Fatalf("requests = %d, want 1 for a thread whose total is already satisfied", requests)
	}
}

// TestGiteaListRepoLabels_UsesTotalCountWithoutLink covers Forgejo returning
// X-Total-Count for labels without a Link header.
func TestGiteaListRepoLabels_UsesTotalCountWithoutLink(t *testing.T) {
	var pages []string
	mux := http.NewServeMux()
	mux.HandleFunc("/api/v1/repos/acme/widget/labels", func(w http.ResponseWriter, r *http.Request) {
		page := r.URL.Query().Get("page")
		pages = append(pages, page)
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("X-Total-Count", "35")
		count := 20
		if page == "2" {
			count = 15
		}
		out := make([]map[string]any, 0, count)
		for i := 0; i < count; i++ {
			out = append(out, map[string]any{"id": len(pages)*1000 + i, "name": "label"})
		}
		_ = json.NewEncoder(w).Encode(out)
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	provider, _ := newGiteaIssueProvider(t, srv.URL)
	labels, err := provider.ListRepoLabels(context.Background(), "acme", "widget")
	if err != nil {
		t.Fatalf("ListRepoLabels: %v", err)
	}
	if len(labels) != 35 || len(pages) != 2 {
		t.Fatalf("labels = %d over pages %v, want 35 over two pages", len(labels), pages)
	}
}

// TestGiteaListRepoLabels_EmptyPageWithOutstandingTotalFailsRetryable covers a
// concurrent insert between Forgejo's page query and its count query: the total
// promises a row the empty next page cannot deliver. Paging must stop and the
// incomplete read must fail as retryable, not loop or return a partial set.
func TestGiteaListRepoLabels_EmptyPageWithOutstandingTotalFailsRetryable(t *testing.T) {
	requests := 0
	mux := http.NewServeMux()
	mux.HandleFunc("/api/v1/repos/acme/widget/labels", func(w http.ResponseWriter, r *http.Request) {
		requests++
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("X-Total-Count", "16")
		if r.URL.Query().Get("page") == "1" {
			out := make([]map[string]any, 0, 15)
			for i := 0; i < 15; i++ {
				out = append(out, map[string]any{"id": i + 1, "name": "label"})
			}
			_ = json.NewEncoder(w).Encode(out)
			return
		}
		_ = json.NewEncoder(w).Encode([]map[string]any{})
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	provider, _ := newGiteaIssueProvider(t, srv.URL)
	labels, err := provider.ListRepoLabels(context.Background(), "acme", "widget")
	if !errors.Is(err, ErrPaginationInconsistent) {
		t.Fatalf("err = %v, want ErrPaginationInconsistent", err)
	}
	if labels != nil {
		t.Fatalf("labels = %v, want no partial set", labels)
	}
	if requests != 2 {
		t.Fatalf("requests = %d, want 2 with no third page request", requests)
	}
}

// TestGiteaListIssuesPage_EmptyPageIsTerminal guards the issue stream against a
// stale Link header on an empty page.
func TestGiteaListIssuesPage_EmptyPageIsTerminal(t *testing.T) {
	requests := 0
	mux := http.NewServeMux()
	mux.HandleFunc("/api/v1/repos/acme/widget/issues", func(w http.ResponseWriter, _ *http.Request) {
		requests++
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Link", `<http://forgejo.example.com/api/v1/repos/acme/widget/issues?page=2>; rel="next"`)
		_ = json.NewEncoder(w).Encode([]map[string]any{})
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	provider, _ := newGiteaIssueProvider(t, srv.URL)
	issues, info, err := provider.(PaginatedIssueProvider).ListIssuesPage(context.Background(), "acme", "widget", ListIssueOptions{
		State: "all", PerPage: 50, Page: 1,
	})
	if err != nil {
		t.Fatalf("ListIssuesPage: %v", err)
	}
	if info.HasNext {
		t.Fatal("hasNext = true for an empty page")
	}
	if len(issues) != 0 || requests != 1 {
		t.Fatalf("issues = %d after %d request(s), want 0 after 1", len(issues), requests)
	}
}
