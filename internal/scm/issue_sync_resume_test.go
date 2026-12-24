//go:build test

package scm

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strconv"
	"sync"
	"testing"
	"time"

	"windshift/internal/sso"
	"windshift/internal/testutils"
)

type resumeFixture struct {
	db        *testutils.TestDB
	enc       *sso.SecretEncryption
	feed      *syncFeed
	mu        sync.Mutex
	requests  []string
	since     []string
	intercept func(http.ResponseWriter, *http.Request) bool
}

func newResumeFixture(t *testing.T, provider string, n, density int) *resumeFixture {
	t.Helper()
	f := &resumeFixture{db: testutils.CreateTestDB(t, true), enc: sso.NewSecretEncryption("scale-test-secret-with-enough-length"), feed: newSyncFeed(n, 100, density, false)}
	t.Cleanup(func() { _ = f.db.Close() })
	f.feed.total = true
	f.feed.link = true
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		q := r.URL.Query()
		if q.Has("page") {
			f.requests = append(f.requests, r.URL.Path+":"+q.Get("page"))
			f.since = append(f.since, q.Get("since"))
		}
		if f.intercept != nil && f.intercept(w, r) {
			return
		}
		f.feed.ServeHTTP(w, r)
	}))
	t.Cleanup(server.Close)
	seedRepoCommentSyncConfig(t, f.db, "acme/widget", server.URL)
	token, err := f.enc.Encrypt("pat")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = f.db.Exec("UPDATE workspace_scm_connections SET personal_access_token_encrypted = ? WHERE id = 1", token); err != nil {
		t.Fatal(err)
	}
	if _, err = f.db.Exec("UPDATE scm_providers SET provider_type = ? WHERE id = 1", provider); err != nil {
		t.Fatal(err)
	}
	return f
}

func (f *resumeFixture) service() *IssueSyncService { return NewIssueSyncService(f.db, f.enc) }

func (f *resumeFixture) progress(t *testing.T) map[string]any {
	t.Helper()
	var raw string
	if err := f.db.QueryRow("SELECT sync_progress FROM issue_sync_configs WHERE id=1").Scan(&raw); err != nil {
		t.Fatal(err)
	}
	var p map[string]any
	if err := json.Unmarshal([]byte(raw), &p); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestIssueSyncResumePages(t *testing.T) {
	t.Parallel()
	for _, stream := range []string{"issues", "issues/comments"} {
		t.Run(stream, func(t *testing.T) {
			f := newResumeFixture(t, "github", 225, 1)
			f.feed.beforePage = func(s string, page int) int {
				if s == stream && page == 3 {
					f.feed.beforePage = nil
					return 503
				}
				return 0
			}
			if err := f.service().TriggerSync(t.Context(), 1); err == nil {
				t.Fatal("failed page reported success")
			}
			count := len(f.requests)
			if err := f.service().TriggerSync(t.Context(), 1); err != nil {
				t.Fatal(err)
			}
			if first := f.requests[count]; first != "/repos/acme/widget/"+stream+":3" {
				t.Fatalf("restarted at %s: %v", first, f.requests)
			}
			cfg, err := f.service().GetSyncConfigForWorkspace(t.Context(), 1)
			if err != nil || cfg.LastFullSyncAt == nil || cfg.LastSyncError != "" || cfg.SyncedItemCount != 225 || commentCount(t, f.db) != 225 {
				t.Fatalf("unexpected result %+v: %v", cfg, err)
			}
			p := f.progress(t)
			if p["phase"] != "complete" || p["pages_completed"] != float64(6) {
				t.Fatalf("completion: %v", p)
			}
		})
	}
}

func TestIssueSyncRoundRobin(t *testing.T) {
	t.Parallel()
	f := newResumeFixture(t, "github", 301, 0)
	for _, query := range []string{
		`INSERT INTO workspaces (id,name,key,owner_id) VALUES (2,'Second','SEC',1)`,
		`INSERT INTO workspace_configuration_sets(workspace_id,configuration_set_id) VALUES (2,1)`,
		`INSERT INTO workspace_scm_connections(id,workspace_id,scm_provider_id,enabled,personal_access_token_encrypted) SELECT 2,2,scm_provider_id,true,personal_access_token_encrypted FROM workspace_scm_connections WHERE id=1`,
		`INSERT INTO workspace_repositories(id,workspace_scm_connection_id,repository_external_id,repository_name,repository_url) VALUES (2,2,'second','acme/small','https://example.org/acme/small')`,
		`INSERT INTO issue_sync_configs (id,workspace_repository_id,sync_enabled,status_mapping,reverse_status_mapping,default_item_type_id) SELECT 2,2,true,status_mapping,reverse_status_mapping,default_item_type_id FROM issue_sync_configs WHERE id=1`,
	} {
		if _, err := f.db.Exec(query); err != nil {
			t.Fatal(err)
		}
	}
	f.intercept = func(w http.ResponseWriter, r *http.Request) bool {
		if r.URL.Path != "/repos/acme/small/issues" {
			return false
		}
		_, _ = w.Write([]byte("[]"))
		return true
	}
	if err := f.service().SyncAll(t.Context()); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(f.requests[:2], []string{"/repos/acme/widget/issues:1", "/repos/acme/small/issues:1"}) {
		t.Fatal(f.requests)
	}
}

func TestIssueSyncInterruptedPollReleasesLock(t *testing.T) {
	t.Parallel()
	f := newResumeFixture(t, "github", 125, 0)
	svc := f.service()
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	blocked := make(chan struct{})
	f.intercept = func(w http.ResponseWriter, r *http.Request) bool {
		if len(f.requests) != 2 {
			return false
		}
		close(blocked)
		<-ctx.Done()
		return true
	}
	done := make(chan error, 1)
	go func() { done <- svc.SyncAll(ctx) }()
	select {
	case err := <-done:
		t.Fatalf("poll exited before second page: %v", err)
	case <-blocked:
	}
	if !svc.SyncRunning(1) || !errors.Is(svc.TriggerSync(t.Context(), 1), ErrSyncInProgress) {
		t.Fatal("manual run overlapped a live poll")
	}
	cancel()
	if err := <-done; !errors.Is(err, context.Canceled) || svc.SyncRunning(1) {
		t.Fatalf("interrupted run: %v", err)
	}
	if err := svc.TriggerSync(t.Context(), 1); err != nil {
		t.Fatal(err)
	}
	if len(f.requests) != 4 || f.requests[1] != f.requests[2] {
		t.Fatalf("did not resume at interrupted page: %v", f.requests)
	}
}

func TestIssueSyncRestartAfterPROnlyPage(t *testing.T) {
	t.Parallel()
	f := newResumeFixture(t, "github", 0, 0)
	f.feed = newSyncFeed(225, 100, 1, true)
	f.feed.link = true
	// Drop all in-memory state after committing two turns, without a failure
	// handler or cleanup. Page two contains only PRs; all timestamps tie.
	job, err := f.service().loadSyncJob(t.Context(), 1, initialSync)
	if err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := job.turn(t.Context()); err != nil {
			t.Fatal(err)
		}
	}
	if p := f.progress(t); p["next_page"] != float64(3) || p["pages_completed"] != float64(2) {
		t.Fatal(p)
	}
	f.feed.mu.Lock()
	f.feed.issues[0].Title = "Edited during import"
	f.feed.issues[0].Updated = time.Now().UTC()
	f.feed.mu.Unlock()
	if err := f.service().SyncAll(t.Context()); err != nil {
		t.Fatal(err)
	}
	if f.requests[2] != "/repos/acme/widget/issues:3" || f.since[2] != "" {
		t.Fatalf("replayed completed pages: %v", f.requests)
	}
	cfg, err := f.service().GetSyncConfigForWorkspace(t.Context(), 1)
	if err != nil || cfg.SyncedItemCount != 225 || commentCount(t, f.db) != 225 || !cfg.LastFullSyncAt.Truncate(time.Microsecond).Equal(job.config.Progress.StartedAt.Truncate(time.Microsecond)) {
		t.Fatalf("after resume: %+v, %v", cfg, err)
	}
	if err := f.service().SyncAll(t.Context()); err != nil {
		t.Fatal(err)
	}
	var total, updated int
	if err := f.db.QueryRow(`SELECT COUNT(*), COUNT(CASE WHEN title='Edited during import' THEN 1 END) FROM items`).Scan(&total, &updated); err != nil || total != 225 || updated != 1 || commentCount(t, f.db) != 225 {
		t.Fatalf("after overlap: total %d, edited %d, %v", total, updated, err)
	}
}

func TestIssueSyncRetryBudget(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		provider string
		status   int
		hint     bool
		calls    int
	}{
		{"github", 429, true, 3}, {"gitea", 429, true, 3}, {"github", 403, true, 3}, {"github", 403, false, 1}, {"gitea", 403, false, 1},
	} {
		t.Run(fmt.Sprintf("%s-%d-%t", tc.provider, tc.status, tc.hint), func(t *testing.T) {
			f := newResumeFixture(t, tc.provider, 1, 0)
			f.intercept = func(w http.ResponseWriter, r *http.Request) bool {
				if tc.hint {
					w.Header().Set("Retry-After", "0")
				}
				w.WriteHeader(tc.status)
				return true
			}
			err := f.service().TriggerSync(t.Context(), 1)
			if err == nil || errors.Is(err, ErrRateLimited) != tc.hint || len(f.requests) != tc.calls {
				t.Fatalf("%v, requests=%v", err, f.requests)
			}
			if err := f.service().SyncAll(t.Context()); err != nil || len(f.requests) != tc.calls {
				t.Fatalf("polled again during cooldown: %v %v", err, f.requests)
			}
		})
	}
}

func TestIssueSyncRetryRecovery(t *testing.T) {
	t.Parallel()
	f := newResumeFixture(t, "github", 150, 0)
	f.intercept = func(w http.ResponseWriter, r *http.Request) bool {
		if len(f.requests) != 2 {
			return false
		}
		w.Header().Set("Retry-After", "0")
		w.WriteHeader(429)
		return true
	}
	if err := f.service().TriggerSync(t.Context(), 1); err != nil {
		t.Fatal(err)
	}
	if len(f.requests) != 4 || f.requests[1] != f.requests[2] {
		t.Fatalf("wrong page retried: %v", f.requests)
	}
	p := f.progress(t)
	if p["phase"] != "complete" || p["failures"] != float64(1) || p["retry_at"] != nil {
		t.Fatal(p)
	}
}

func TestIssueSyncGitHubReset(t *testing.T) {
	t.Parallel()
	f := newResumeFixture(t, "github", 1, 0)
	reset := time.Now().UTC().Add(time.Hour).Truncate(time.Second)
	f.intercept = func(w http.ResponseWriter, r *http.Request) bool {
		w.Header().Set("X-RateLimit-Remaining", "0")
		w.Header().Set("X-RateLimit-Reset", strconv.FormatInt(reset.Unix(), 10))
		w.WriteHeader(403)
		return true
	}
	if err := f.service().TriggerSync(t.Context(), 1); !errors.Is(err, ErrRateLimited) {
		t.Fatal(err)
	}
	if p := f.progress(t); p["retry_at"] != reset.Format(time.RFC3339) || len(f.requests) != 1 {
		t.Fatal(p)
	}
}

func TestIssueSyncRetryAfterRestart(t *testing.T) {
	t.Parallel()
	f := newResumeFixture(t, "gitea", 120, 0)
	f.intercept = func(w http.ResponseWriter, r *http.Request) bool {
		if r.URL.Query().Get("page") != "2" {
			return false
		}
		w.Header().Set("Retry-After", "3600")
		w.WriteHeader(429)
		return true
	}
	if err := f.service().TriggerSync(t.Context(), 1); !errors.Is(err, ErrRateLimited) {
		t.Fatal(err)
	}
	p := f.progress(t)
	if p["phase"] != "issues" || p["pages_completed"] != float64(1) || p["remaining_pages"] != float64(2) || p["retry_at"] == nil {
		t.Fatalf("lost partial progress: %v", p)
	}
	if err := f.service().SyncAll(t.Context()); err != nil {
		t.Fatal(err)
	}
	if len(f.requests) != 2 {
		t.Fatalf("ignored backoff: %v", f.requests)
	}
}

func TestIssueSyncDailyBudget(t *testing.T) {
	t.Parallel()
	f := newResumeFixture(t, "github", 250, 1)
	if err := f.service().TriggerSync(t.Context(), 1); err != nil {
		t.Fatal(err)
	}
	recent := time.Now().Add(-5 * time.Minute).UTC().Truncate(time.Second)
	if _, err := f.db.Exec("UPDATE issue_sync_configs SET last_full_sync_at=?, sync_progress='{}' WHERE id=1", recent); err != nil {
		t.Fatal(err)
	}
	f.feed.mu.Lock()
	for i := range f.feed.issues {
		f.feed.issues[i].Updated = recent.Add(-time.Hour)
		f.feed.comments[i].Updated = recent.Add(-time.Hour)
	}
	f.feed.issues[0].Title = "Recovered"
	f.feed.issues[249].Updated = recent.Add(time.Minute)
	f.feed.issues[249].Title = "Current"
	f.feed.mu.Unlock()
	f.feed.takeCounts()
	if err := f.service().SyncAll(t.Context()); err != nil {
		t.Fatal(err)
	}
	calls := f.feed.takeCounts()
	if calls.issues != 2 || calls.comments != 2 || calls.threads != 0 || calls.details != 0 {
		t.Fatalf("daily budget: %+v", calls)
	}
	var n int
	if err := f.db.QueryRow(`SELECT COUNT(*) FROM items WHERE title IN ('Recovered','Current')`).Scan(&n); err != nil || n != 2 {
		t.Fatalf("reconciled %d: %v", n, err)
	}
	if err := f.service().SyncAll(t.Context()); err != nil {
		t.Fatal(err)
	}
	if calls = f.feed.takeCounts(); calls.issues != 1 || calls.comments != 1 {
		t.Fatalf("repeated daily sweep: %+v", calls)
	}
}
