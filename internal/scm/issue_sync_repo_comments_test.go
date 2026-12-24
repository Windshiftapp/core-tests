//go:build test

package scm

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"windshift/internal/models"
	"windshift/internal/services"
	"windshift/internal/sso"
	"windshift/internal/testutils"
)

// repoCommentFakeProvider implements the issue surface plus the optional
// repository-comment capability. The embedded nil interface supplies the
// methods these tests never call.
type repoCommentFakeProvider struct {
	IssueProvider

	issues         []Issue
	issueByNumber  map[int]Issue
	threadsByIssue map[int][]IssueComment
	pages          [][]RepoComment
	pageErr        error
	threadErr      error
	mu             sync.Mutex
	threads        int
	comments       int
	getIssues      int
}

// Drive the same turns with an injected provider and an explicit checkpoint.
func (s *IssueSyncService) syncConfig(ctx context.Context, provider IssueProvider, config *models.IssueSyncConfig, name string) (time.Time, error) {
	job, err := newSyncJob(s, provider, config, name, false)
	if err != nil {
		return time.Time{}, err
	}
	for config.Progress.Phase != "complete" {
		if _, err := job.batch(ctx); err != nil {
			return time.Time{}, err
		}
	}
	return config.Progress.StartedAt, nil
}

func (f *repoCommentFakeProvider) ListIssuesPage(_ context.Context, _, _ string, opts ListIssueOptions) ([]Issue, PageInfo, error) {
	start := (opts.Page - 1) * opts.PerPage
	if start >= len(f.issues) {
		return nil, PageInfo{}, nil
	}
	end := start + opts.PerPage
	if end > len(f.issues) {
		end = len(f.issues)
	}
	return f.issues[start:end], PageInfo{HasNext: end < len(f.issues)}, nil
}

func (f *repoCommentFakeProvider) GetIssue(_ context.Context, _, _ string, number int) (*Issue, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.getIssues++
	issue, ok := f.issueByNumber[number]
	if !ok {
		return nil, ErrNotFound
	}
	return &issue, nil
}

func (f *repoCommentFakeProvider) ListIssueComments(_ context.Context, _, _ string, number int) ([]IssueComment, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.threads++
	if f.threadErr != nil {
		return nil, f.threadErr
	}
	return f.threadsByIssue[number], nil
}

func (f *repoCommentFakeProvider) ListRepoCommentsPage(_ context.Context, _, _ string, since *time.Time, page, _ int) ([]RepoComment, PageInfo, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.comments++
	if f.pageErr != nil {
		return nil, PageInfo{}, f.pageErr
	}
	if page-1 >= len(f.pages) {
		return nil, PageInfo{}, nil
	}
	return f.pages[page-1], PageInfo{HasNext: page < len(f.pages)}, nil
}

func (f *repoCommentFakeProvider) ProviderDisplayName() string { return "Forgejo" }

func (f *repoCommentFakeProvider) threadCalls() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.threads
}

func (f *repoCommentFakeProvider) pageCalls() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.comments
}

func (f *repoCommentFakeProvider) getIssueCalls() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.getIssues
}

// seedRepoCommentSyncConfig creates the minimum workspace, connection,
// repository and config rows the sync path reads. The returned config is the
// in-memory form syncConfig expects.
func seedRepoCommentSyncConfig(t *testing.T, tdb *testutils.TestDB, repoName, baseURL string) *models.IssueSyncConfig {
	t.Helper()
	if _, err := tdb.Exec("INSERT INTO workspaces(id, name, key, owner_id) VALUES (1, 'WI Repo Comments', 'WRC', 1)"); err != nil {
		t.Fatalf("seed workspace: %v", err)
	}
	if _, err := tdb.Exec("INSERT INTO workspace_configuration_sets(workspace_id, configuration_set_id) VALUES (1, 1)"); err != nil {
		t.Fatalf("assign configuration set: %v", err)
	}
	if _, err := tdb.Exec(`
		INSERT INTO scm_providers(id, slug, name, provider_type, auth_method, enabled, base_url)
		VALUES (1, 'repo-comments', 'Repo Comments', 'gitea', 'pat', true, ?)
	`, baseURL); err != nil {
		t.Fatalf("seed provider: %v", err)
	}
	if _, err := tdb.Exec(`
		INSERT INTO workspace_scm_connections(id, workspace_id, scm_provider_id, enabled, personal_access_token_encrypted)
		VALUES (1, 1, 1, true, '')
	`); err != nil {
		t.Fatalf("seed connection: %v", err)
	}
	if _, err := tdb.Exec(`
		INSERT INTO workspace_repositories(id, workspace_scm_connection_id, repository_external_id, repository_name, repository_url)
		VALUES (1, 1, 'ext-1', ?, ?)
	`, repoName, baseURL+"/"+repoName); err != nil {
		t.Fatalf("seed repository: %v", err)
	}
	var taskTypeID int
	if err := tdb.QueryRow("SELECT id FROM item_types WHERE name = 'Task'").Scan(&taskTypeID); err != nil {
		t.Fatalf("load Task item type: %v", err)
	}
	var openStatusID, doneStatusID int
	if err := tdb.QueryRow("SELECT id FROM statuses WHERE name = 'Open'").Scan(&openStatusID); err != nil {
		t.Fatalf("load Open status: %v", err)
	}
	if err := tdb.QueryRow("SELECT id FROM statuses WHERE name = 'Done'").Scan(&doneStatusID); err != nil {
		t.Fatalf("load Done status: %v", err)
	}
	statusMapping, _ := json.Marshal(map[string]int{"open": openStatusID, "closed": doneStatusID})
	reverseStatus, _ := json.Marshal(map[string]string{
		fmt.Sprintf("%d", openStatusID): "open",
		fmt.Sprintf("%d", doneStatusID): "closed",
	})
	if _, err := tdb.Exec(`
		INSERT INTO issue_sync_configs (
			id, workspace_repository_id, sync_enabled, status_mapping, reverse_status_mapping,
			label_sync_mode, filter_labels, sync_comments, default_item_type_id
		) VALUES (1, 1, true, ?, ?, 'none', '[]', true, ?)
	`, string(statusMapping), string(reverseStatus), taskTypeID); err != nil {
		t.Fatalf("seed config: %v", err)
	}
	return &models.IssueSyncConfig{
		ID:                    1,
		WorkspaceRepositoryID: 1,
		WorkspaceID:           1,
		SyncEnabled:           true,
		StatusMapping:         string(statusMapping),
		ReverseStatusMapping:  string(reverseStatus),
		LabelSyncMode:         models.IssueSyncLabelNone,
		FilterLabels:          "[]",
		AssigneeMappings:      "{}",
		MilestoneMappings:     "{}",
		DefaultItemTypeID:     &taskTypeID,
		SyncComments:          true,
	}
}

// seedTrackedIssues inserts one item and one issue_sync_items row per issue so
// the sync run can skip item updates and only exercise comment reconciliation.
func seedTrackedIssues(t *testing.T, tdb *testutils.TestDB, count int, updatedAt time.Time) []Issue {
	t.Helper()
	issues := make([]Issue, count)
	var taskTypeID int
	if err := tdb.QueryRow("SELECT id FROM item_types WHERE name = 'Task'").Scan(&taskTypeID); err != nil {
		t.Fatalf("load Task item type: %v", err)
	}
	for i := 0; i < count; i++ {
		number := i + 1
		itemID, err := services.CreateItem(tdb, services.ItemCreationParams{
			WorkspaceID: 1, ItemTypeID: &taskTypeID, Title: fmt.Sprintf("issue %d", number),
		})
		if err != nil {
			t.Fatalf("seed item %d: %v", number, err)
		}
		if _, err := tdb.ExecWrite(`
			INSERT INTO issue_sync_items (
				issue_sync_config_id, item_id, github_issue_number, github_issue_id,
				github_issue_url, last_synced_at, last_github_updated_at
			) VALUES (1, ?, ?, ?, ?, ?, ?)
		`, itemID, number, number, fmt.Sprintf("https://forgejo.test/acme/widget/issues/%d", number), updatedAt, updatedAt); err != nil {
			t.Fatalf("seed sync item %d: %v", number, err)
		}
		issues[i] = Issue{
			ID:        int64(number),
			Number:    number,
			Title:     fmt.Sprintf("issue %d", number),
			State:     "open",
			URL:       fmt.Sprintf("https://forgejo.test/acme/widget/issues/%d", number),
			CreatedAt: updatedAt,
			UpdatedAt: updatedAt,
		}
	}
	return issues
}

func commentCount(t *testing.T, tdb *testutils.TestDB) int {
	t.Helper()
	var count int
	if err := tdb.QueryRow("SELECT COUNT(*) FROM comments").Scan(&count); err != nil {
		t.Fatalf("count comments: %v", err)
	}
	return count
}

func commentContent(t *testing.T, tdb *testutils.TestDB, itemID int) []string {
	t.Helper()
	rows, err := tdb.Query("SELECT content FROM comments WHERE item_id = ? ORDER BY id", itemID)
	if err != nil {
		t.Fatalf("query comments: %v", err)
	}
	defer func() { _ = rows.Close() }()
	var out []string
	for rows.Next() {
		var content string
		if err := rows.Scan(&content); err != nil {
			t.Fatalf("scan comment: %v", err)
		}
		out = append(out, content)
	}
	return out
}

// TestSyncConfig_RepoCommentsAvoidPerIssueThreads is the performance contract:
// a 5,000-issue cold import must read comments in repository pages and never
// request an issue thread.
func TestSyncConfig_RepoCommentsAvoidPerIssueThreads(t *testing.T) {
	tdb := testutils.CreateTestDB(t, true)
	config := seedRepoCommentSyncConfig(t, tdb, "acme/widget", "https://forgejo.test")
	// A cold import starts with no checkpoint; the repository feed is read from
	// the beginning.
	config.LastFullSyncAt = nil
	checkpoint := time.Now().Add(-time.Hour).UTC().Truncate(time.Second)
	updatedAt := checkpoint.Add(2 * time.Minute)
	issues := seedTrackedIssues(t, tdb, 5000, updatedAt)

	fake := &repoCommentFakeProvider{
		issues: issues,
		pages: [][]RepoComment{{
			{IssueNumber: 1, Comment: IssueComment{ID: 1001, Body: "tracked one", User: User{Username: "alice"}, UpdatedAt: checkpoint.Add(time.Minute)}},
			{IssueNumber: 5001, Comment: IssueComment{ID: 1002, Body: "untracked", User: User{Username: "bob"}, UpdatedAt: checkpoint.Add(time.Minute)}},
		}, {
			{IssueNumber: 2, Comment: IssueComment{ID: 1003, Body: "tracked two", User: User{Username: "carol"}, UpdatedAt: checkpoint.Add(time.Minute)}},
		}},
	}

	svc := NewIssueSyncService(tdb, nil)
	if _, err := svc.syncConfig(context.Background(), fake, config, "acme/widget"); err != nil {
		t.Fatalf("syncConfig: %v", err)
	}
	if got := fake.threadCalls(); got != 0 {
		t.Fatalf("per-issue thread requests = %d, want 0", got)
	}
	if got := fake.pageCalls(); got != 2 {
		t.Fatalf("repository comment page requests = %d, want 2", got)
	}
	if got := commentCount(t, tdb); got != 2 {
		t.Fatalf("comments = %d, want only the two tracked-issue comments", got)
	}
	for _, itemID := range []int{1, 2} {
		if got := commentContent(t, tdb, itemID); len(got) != 1 {
			t.Fatalf("item %d comments = %v, want one", itemID, got)
		}
	}
	if got := commentContent(t, tdb, 3); len(got) != 0 {
		t.Fatalf("untracked issue wrote comments: %v", got)
	}
}

func TestSyncConfig_DuplicateRowsWithinPage(t *testing.T) {
	t.Parallel()
	db := testutils.CreateTestDB(t, true)
	t.Cleanup(func() { _ = db.Close() })
	config := seedRepoCommentSyncConfig(t, db, "acme/widget", "https://forgejo.test")
	old := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	issue := Issue{ID: 1, Number: 1, Title: "Initial", State: "open", UpdatedAt: old}
	edited := issue
	edited.Title, edited.UpdatedAt = "Latest", old.Add(time.Minute)
	fake := &repoCommentFakeProvider{
		issues: []Issue{issue, edited},
		pages: [][]RepoComment{{
			{IssueNumber: 1, Comment: IssueComment{ID: 10, Body: "Latest", UpdatedAt: edited.UpdatedAt}},
			{IssueNumber: 1, Comment: IssueComment{ID: 10, Body: "Stale", UpdatedAt: old}},
		}},
	}
	svc := NewIssueSyncService(db, nil)
	if _, err := svc.syncConfig(t.Context(), fake, config, "acme/widget"); err != nil {
		t.Fatal(err)
	}
	links, err := svc.GetSyncedItems(t.Context(), config, 25, 0)
	if err != nil || len(links) != 1 || links[0].ItemTitle != "Latest" {
		t.Fatalf("expected only the latest issue: %+v, %v", links, err)
	}
	if bodies := commentContent(t, db, links[0].ItemID); len(bodies) != 1 || !strings.HasSuffix(bodies[0], "\n\nLatest") {
		t.Fatalf("expected only the latest comment: %q", bodies)
	}
}

// TestSyncConfig_RepoCommentsReplayAndEditConverge covers overlapping since
// windows: replayed rows must not duplicate, and an edited comment must update
// in place by updated_at.
func TestSyncConfig_RepoCommentsReplayAndEditConverge(t *testing.T) {
	tdb := testutils.CreateTestDB(t, true)
	config := seedRepoCommentSyncConfig(t, tdb, "acme/widget", "https://forgejo.test")
	checkpoint := time.Now().Add(-time.Hour).UTC().Truncate(time.Second)
	config.LastFullSyncAt = &checkpoint
	updatedAt := checkpoint.Add(2 * time.Minute)
	issues := seedTrackedIssues(t, tdb, 3, updatedAt)

	firstEdit := checkpoint.Add(time.Minute)
	fake := &repoCommentFakeProvider{
		issues: issues,
		pages: [][]RepoComment{{
			{IssueNumber: 1, Comment: IssueComment{ID: 2001, Body: "original", User: User{Username: "alice"}, UpdatedAt: firstEdit}},
			{IssueNumber: 2, Comment: IssueComment{ID: 2002, Body: "unchanged", User: User{Username: "bob"}, UpdatedAt: firstEdit}},
		}},
	}
	svc := NewIssueSyncService(tdb, nil)
	if _, err := svc.syncConfig(context.Background(), fake, config, "acme/widget"); err != nil {
		t.Fatalf("first syncConfig: %v", err)
	}
	if got := commentCount(t, tdb); got != 2 {
		t.Fatalf("first run comments = %d, want 2", got)
	}

	// Second poll replays both rows, edits the first, and adds a third comment.
	fake.pages = [][]RepoComment{{
		{IssueNumber: 1, Comment: IssueComment{ID: 2001, Body: "edited", User: User{Username: "alice"}, UpdatedAt: firstEdit.Add(time.Minute)}},
		{IssueNumber: 2, Comment: IssueComment{ID: 2002, Body: "unchanged", User: User{Username: "bob"}, UpdatedAt: firstEdit}},
		{IssueNumber: 3, Comment: IssueComment{ID: 2003, Body: "new", User: User{Username: "carol"}, UpdatedAt: firstEdit.Add(time.Minute)}},
	}}
	if _, err := svc.syncConfig(context.Background(), fake, config, "acme/widget"); err != nil {
		t.Fatalf("second syncConfig: %v", err)
	}
	if got := commentCount(t, tdb); got != 3 {
		t.Fatalf("second run comments = %d, want 3 (no duplicates)", got)
	}
	if got := commentContent(t, tdb, 1); len(got) != 1 || !strings.Contains(got[0], "edited") {
		t.Fatalf("item 1 comments = %v, want the edited body", got)
	}
	if got := commentContent(t, tdb, 2); len(got) != 1 || !strings.Contains(got[0], "unchanged") {
		t.Fatalf("item 2 comments = %v, want the unchanged body once", got)
	}
	if got := fake.threadCalls(); got != 0 {
		t.Fatalf("per-issue thread requests = %d, want 0 across replays", got)
	}
}

// TestSyncConfig_RepoCommentFailureIsReturned ensures a page failure surfaces
// from syncConfig so callers leave last_full_sync_at untouched.
func TestSyncConfig_RepoCommentFailureIsReturned(t *testing.T) {
	tdb := testutils.CreateTestDB(t, true)
	config := seedRepoCommentSyncConfig(t, tdb, "acme/widget", "https://forgejo.test")
	checkpoint := time.Now().Add(-time.Hour).UTC().Truncate(time.Second)
	config.LastFullSyncAt = &checkpoint
	updatedAt := checkpoint.Add(2 * time.Minute)
	issues := seedTrackedIssues(t, tdb, 1, updatedAt)

	fake := &repoCommentFakeProvider{issues: issues, pageErr: fmt.Errorf("comment feed unavailable")}
	svc := NewIssueSyncService(tdb, nil)
	_, err := svc.syncConfig(context.Background(), fake, config, "acme/widget")
	if err == nil || !strings.Contains(err.Error(), "comment feed unavailable") {
		t.Fatalf("syncConfig error = %v, want the comment feed failure", err)
	}
	if got := fake.threadCalls(); got != 0 {
		t.Fatalf("per-issue thread requests after failure = %d, want 0", got)
	}
	if got := commentCount(t, tdb); got != 0 {
		t.Fatalf("comments after failed run = %d, want 0", got)
	}

	fake.pageErr = nil
	fake.pages = [][]RepoComment{{
		{IssueNumber: 1, Comment: IssueComment{ID: 3001, Body: "recovered", User: User{Username: "alice"}, UpdatedAt: checkpoint.Add(time.Minute)}},
	}}
	if _, err := svc.syncConfig(context.Background(), fake, config, "acme/widget"); err != nil {
		t.Fatalf("retry syncConfig: %v", err)
	}
	if got := commentCount(t, tdb); got != 1 {
		t.Fatalf("comments after retry = %d, want 1", got)
	}
}

// TestTriggerSync_RepoCommentFailureKeepsCheckpoint runs the real Gitea
// adapter against a fake Forgejo host. The first run fails in the repository
// comment pass, so the checkpoint must stay unset; the retry advances it and
// imports the comment without ever requesting an issue thread.
func TestTriggerSync_RepoCommentFailureKeepsCheckpoint(t *testing.T) {
	var mu sync.Mutex
	failComments := true
	threadRequests := 0

	mux := http.NewServeMux()
	mux.HandleFunc("/api/v1/repos/acme/widget/issues", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode([]map[string]any{{
			"id":         1,
			"number":     1,
			"title":      "First issue",
			"body":       "body",
			"state":      "open",
			"html_url":   "https://forgejo.test/acme/widget/issues/1",
			"created_at": "2026-02-03T04:05:06Z",
			"updated_at": "2026-02-03T04:05:06Z",
			"user":       map[string]any{"id": 1, "login": "alice"},
		}})
	})
	mux.HandleFunc("/api/v1/repos/acme/widget/issues/1/comments", func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		threadRequests++
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode([]map[string]any{})
	})
	mux.HandleFunc("/api/v1/repos/acme/widget/issues/comments", func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		fail := failComments
		mu.Unlock()
		if fail {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = io.WriteString(w, `{"message":"comment feed unavailable"}`)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("X-Total-Count", "1")
		_ = json.NewEncoder(w).Encode([]map[string]any{{
			"id":         9001,
			"body":       "synced by the repository feed",
			"issue_url":  "https://forgejo.test/acme/widget/issues/1",
			"created_at": "2026-02-03T04:06:06Z",
			"updated_at": "2026-02-03T04:06:06Z",
			"user":       map[string]any{"id": 1, "login": "alice"},
		}})
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	tdb := testutils.CreateTestDB(t, true)
	config := seedRepoCommentSyncConfig(t, tdb, "acme/widget", srv.URL)
	config.LastFullSyncAt = nil

	enc := sso.NewSecretEncryption("repo-comment-test-secret-with-enough-length")
	patEnc, err := enc.Encrypt("pat")
	if err != nil {
		t.Fatalf("encrypt token: %v", err)
	}
	if _, err := tdb.Exec("UPDATE workspace_scm_connections SET personal_access_token_encrypted = ? WHERE id = 1", patEnc); err != nil {
		t.Fatalf("store token: %v", err)
	}

	svc := NewIssueSyncService(tdb, enc)
	svc.SetUserService(services.NewUserReadService(tdb))

	if err := svc.TriggerSync(context.Background(), 1); err == nil {
		t.Fatal("TriggerSync succeeded with a failing comment feed")
	}
	var lastSync sql.NullTime
	if err := tdb.QueryRow("SELECT last_full_sync_at FROM issue_sync_configs WHERE id = 1").Scan(&lastSync); err != nil {
		t.Fatalf("read checkpoint: %v", err)
	}
	if lastSync.Valid {
		t.Fatalf("checkpoint advanced to %v after a failed comment pass", lastSync.Time)
	}

	mu.Lock()
	failComments = false
	mu.Unlock()
	if err := svc.TriggerSync(context.Background(), 1); err != nil {
		t.Fatalf("retry TriggerSync: %v", err)
	}
	if err := tdb.QueryRow("SELECT last_full_sync_at FROM issue_sync_configs WHERE id = 1").Scan(&lastSync); err != nil {
		t.Fatalf("read checkpoint: %v", err)
	}
	if !lastSync.Valid {
		t.Fatal("checkpoint did not advance after a successful run")
	}
	if got := commentCount(t, tdb); got != 1 {
		t.Fatalf("comments = %d, want 1", got)
	}
	if got := commentContent(t, tdb, 1); len(got) != 1 || !strings.Contains(got[0], "synced by the repository feed") {
		t.Fatalf("item comments = %v, want the repository-feed comment", got)
	}
	mu.Lock()
	defer mu.Unlock()
	if threadRequests != 0 {
		t.Fatalf("per-issue thread requests = %d, want 0", threadRequests)
	}
}

// TestSyncConfig_IncrementalBackfillsNewlyTrackedIssueThread covers an issue
// that only enters the label filter on a later poll: the repository feed starts
// at the checkpoint, so the older thread must be backfilled once.
func TestSyncConfig_IncrementalBackfillsNewlyTrackedIssueThread(t *testing.T) {
	tdb := testutils.CreateTestDB(t, true)
	config := seedRepoCommentSyncConfig(t, tdb, "acme/widget", "https://forgejo.test")
	checkpoint := time.Now().Add(-time.Hour).UTC().Truncate(time.Second)
	config.LastFullSyncAt = &checkpoint
	updatedAt := checkpoint.Add(2 * time.Minute)
	seedTrackedIssues(t, tdb, 0, updatedAt)

	newIssue := Issue{
		ID: 10, Number: 10, Title: "newly tracked", State: "open",
		URL: "https://forgejo.test/acme/widget/issues/10", CreatedAt: updatedAt, UpdatedAt: updatedAt,
	}
	oldComment := IssueComment{ID: 5001, Body: "monday discussion", User: User{Username: "alice"}, UpdatedAt: checkpoint.Add(-time.Hour)}
	recentComment := IssueComment{ID: 5002, Body: "today", User: User{Username: "bob"}, UpdatedAt: checkpoint.Add(time.Minute)}
	fake := &repoCommentFakeProvider{
		issues:         []Issue{newIssue},
		issueByNumber:  map[int]Issue{10: newIssue},
		threadsByIssue: map[int][]IssueComment{10: {oldComment, recentComment}},
		pages:          [][]RepoComment{{{IssueNumber: 10, Comment: recentComment}}},
	}

	svc := NewIssueSyncService(tdb, nil)
	if _, err := svc.syncConfig(context.Background(), fake, config, "acme/widget"); err != nil {
		t.Fatalf("syncConfig: %v", err)
	}
	if got := fake.threadCalls(); got != 1 {
		t.Fatalf("per-issue thread requests = %d, want 1 backfill", got)
	}
	var itemID int
	if err := tdb.QueryRow("SELECT item_id FROM issue_sync_items WHERE github_issue_number = 10").Scan(&itemID); err != nil {
		t.Fatalf("look up new item: %v", err)
	}
	comments := commentContent(t, tdb, itemID)
	if len(comments) != 2 {
		t.Fatalf("new issue comments = %v, want the older thread plus the feed row", comments)
	}
	if !strings.Contains(comments[0], "monday discussion") {
		t.Fatalf("first comment = %q, want the backfilled body", comments[0])
	}
}

// TestSyncConfig_RepoCommentsSkipIssuesNoLongerMatchingFilter covers label
// removal: the mapping survives, but comments must not be imported once the
// issue stops matching the filter.
func TestSyncConfig_RepoCommentsSkipIssuesNoLongerMatchingFilter(t *testing.T) {
	tdb := testutils.CreateTestDB(t, true)
	config := seedRepoCommentSyncConfig(t, tdb, "acme/widget", "https://forgejo.test")
	checkpoint := time.Now().Add(-time.Hour).UTC().Truncate(time.Second)
	config.LastFullSyncAt = &checkpoint
	config.FilterLabels = `["bug"]`
	updatedAt := checkpoint.Add(2 * time.Minute)
	seedTrackedIssues(t, tdb, 2, updatedAt)

	fake := &repoCommentFakeProvider{
		issueByNumber: map[int]Issue{
			1: {Number: 1, Labels: []IssueLabel{{Name: "other"}}},
			2: {Number: 2, Labels: []IssueLabel{{Name: "bug"}}},
		},
		pages: [][]RepoComment{{
			{IssueNumber: 1, Comment: IssueComment{ID: 6001, Body: "no longer matches", User: User{Username: "alice"}, UpdatedAt: checkpoint.Add(time.Minute)}},
			{IssueNumber: 2, Comment: IssueComment{ID: 6002, Body: "still matches", User: User{Username: "bob"}, UpdatedAt: checkpoint.Add(time.Minute)}},
		}},
	}

	svc := NewIssueSyncService(tdb, nil)
	if _, err := svc.syncConfig(context.Background(), fake, config, "acme/widget"); err != nil {
		t.Fatalf("syncConfig: %v", err)
	}
	if got := fake.getIssueCalls(); got != 2 {
		t.Fatalf("eligibility reads = %d, want 2", got)
	}
	if got := commentCount(t, tdb); got != 1 {
		t.Fatalf("comments = %d, want only the still-matching issue", got)
	}
	if got := commentContent(t, tdb, 1); len(got) != 0 {
		t.Fatalf("ineligible issue comments = %v, want none", got)
	}
	if got := commentContent(t, tdb, 2); len(got) != 1 || !strings.Contains(got[0], "still matches") {
		t.Fatalf("eligible issue comments = %v, want one", got)
	}
}
