//go:build test

package scm

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"windshift/internal/testutils"
)

func seedIssueSyncWebhookStateRepo(t *testing.T, tdb *testutils.TestDB) int {
	t.Helper()
	workspaceID := testutils.InsertID(t, tdb.Database, `
		INSERT INTO workspaces (name, key, description)
		VALUES ('Webhook State WS', 'WHS', '')`)
	providerID := testutils.InsertID(t, tdb.Database, `
		INSERT INTO scm_providers (slug, name, provider_type, auth_method, enabled)
		VALUES ('gitea-webhook-state', 'Forgejo', 'gitea', 'pat', true)`)
	connectionID := testutils.InsertID(t, tdb.Database, `
		INSERT INTO workspace_scm_connections (workspace_id, scm_provider_id)
		VALUES (?, ?)`, workspaceID, providerID)
	return testutils.InsertID(t, tdb.Database, `
		INSERT INTO workspace_repositories
			(workspace_scm_connection_id, repository_external_id, repository_name, repository_url, default_branch)
		VALUES (?, '7', 'acme/widget', 'https://forgejo.example/acme/widget', 'main')`, connectionID)
}

func TestIssueSyncWebhookStateDistinguishesConfiguredSubscribedAndDelivered(t *testing.T) {
	tdb := testutils.CreateTestDB(t, true)
	t.Cleanup(func() { _ = tdb.Close() })

	repoID := seedIssueSyncWebhookStateRepo(t, tdb)
	baseEvents, _ := json.Marshal([]string{"push", "pull_request", "release"})
	if _, err := tdb.Exec(`
		INSERT INTO scm_webhooks (workspace_repository_id, webhook_key, webhook_external_id, webhook_secret_encrypted, events)
		VALUES (?, 'key-base', '77', 'encrypted', ?)
	`, repoID, string(baseEvents)); err != nil {
		t.Fatalf("seed base webhook: %v", err)
	}

	service := NewIssueSyncService(tdb.Database, nil)
	state, err := service.GetWebhookState(context.Background(), repoID)
	if err != nil {
		t.Fatalf("get webhook state: %v", err)
	}
	if !state.Managed || !state.Configured || !state.Active {
		t.Fatalf("state = %+v, want managed/configured/active", state)
	}
	if state.Subscribed {
		t.Fatal("a base-events hook must not report issue-event subscription")
	}
	if state.DeliveryConfirmed {
		t.Fatal("a hook without deliveries must not report delivery confirmation")
	}

	issueEvents, _ := json.Marshal([]string{"push", "pull_request", "release", "issues", "issue_comment"})
	deliveredAt := time.Now().UTC().Truncate(time.Second)
	if _, err := tdb.Exec(`
		UPDATE scm_webhooks SET events = ?, last_delivery_at = ? WHERE workspace_repository_id = ?
	`, string(issueEvents), deliveredAt, repoID); err != nil {
		t.Fatalf("update webhook events: %v", err)
	}

	state, err = service.GetWebhookState(context.Background(), repoID)
	if err != nil {
		t.Fatalf("get webhook state after update: %v", err)
	}
	if !state.Subscribed {
		t.Fatal("issue-event subscription was not detected")
	}
	if !state.DeliveryConfirmed || state.LastDeliveryAt == nil {
		t.Fatal("delivery confirmation was not reported")
	}
}

func TestWebhookEventsIncludeIssueEvents(t *testing.T) {
	cases := []struct {
		raw  string
		want bool
	}{
		{`[]`, false},
		{`["push","pull_request","release"]`, false},
		{`["push","issues"]`, false},
		{`["push","issue_comment"]`, false},
		{`["push","issues","issue_comment"]`, true},
		{`not-json`, false},
	}
	for _, tc := range cases {
		if got := webhookEventsIncludeIssueEvents(tc.raw); got != tc.want {
			t.Fatalf("webhookEventsIncludeIssueEvents(%q) = %v, want %v", tc.raw, got, tc.want)
		}
	}
}

// TestGiteaListIssuesPage_UsesTotalCountWhenServerCapsThePage covers a Forgejo
// server that returns fewer rows than requested without a Link header. The
// X-Total-Count header is the only signal that older issues remain.
func TestGiteaListIssuesPage_UsesTotalCountWhenServerCapsThePage(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/api/v1/repos/acme/widget/issues", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("page") != "1" {
			t.Errorf("unexpected page %q", r.URL.Query().Get("page"))
		}
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("X-Total-Count", "65")
		out := make([]map[string]any, 0, 20)
		for i := 1; i <= 20; i++ {
			out = append(out, map[string]any{"id": i, "number": i, "title": "issue", "state": "open"})
		}
		_ = json.NewEncoder(w).Encode(out)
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
	if len(issues) != 20 {
		t.Fatalf("issues = %d, want 20", len(issues))
	}
	if !info.HasNext {
		t.Fatal("hasNext = false for a capped page reporting 65 total rows; older issues would be skipped")
	}
}

// TestGiteaListIssuesPage_CompleteSweepUnderServerCap walks a capped feed to
// completion. With 65 issues, 50 requested per page, 20 returned per page and
// no Link header, termination must follow the rows actually returned so the
// final five issues are imported.
func TestGiteaListIssuesPage_CompleteSweepUnderServerCap(t *testing.T) {
	const total = 65
	const cap = 20
	var pagesSeen []string
	mux := http.NewServeMux()
	mux.HandleFunc("/api/v1/repos/acme/widget/issues", func(w http.ResponseWriter, r *http.Request) {
		page := 1
		if value := r.URL.Query().Get("page"); value != "" {
			fmt.Sscanf(value, "%d", &page)
		}
		pagesSeen = append(pagesSeen, r.URL.Query().Get("page"))
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("X-Total-Count", "65")
		start := (page - 1) * cap
		if start >= total {
			_ = json.NewEncoder(w).Encode([]map[string]any{})
			return
		}
		end := start + cap
		if end > total {
			end = total
		}
		out := make([]map[string]any, 0, cap)
		for i := start + 1; i <= end; i++ {
			out = append(out, map[string]any{"id": i, "number": i, "title": "issue", "state": "open"})
		}
		_ = json.NewEncoder(w).Encode(out)
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	provider, _ := newGiteaIssueProvider(t, srv.URL)
	var imported []int
	for page := 1; page <= 10; page++ {
		issues, info, err := provider.(PaginatedIssueProvider).ListIssuesPage(context.Background(), "acme", "widget", ListIssueOptions{
			State: "all", PerPage: 50, Page: page,
		})
		if err != nil {
			t.Fatalf("ListIssuesPage page %d: %v", page, err)
		}
		for _, issue := range issues {
			imported = append(imported, issue.Number)
		}
		if !info.HasNext {
			break
		}
	}
	if len(imported) != total {
		t.Fatalf("imported %d issues, want %d across pages %v", len(imported), total, pagesSeen)
	}
	for i, number := range imported {
		if number != i+1 {
			t.Fatalf("imported[%d] = %d, want %d", i, number, i+1)
		}
	}
	if imported[len(imported)-1] != 65 {
		t.Fatalf("last imported issue = %d, want 65", imported[len(imported)-1])
	}
}
