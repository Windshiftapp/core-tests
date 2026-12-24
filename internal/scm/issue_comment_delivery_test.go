//go:build test

package scm

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"windshift/internal/database"
	"windshift/internal/services"
	"windshift/internal/sso"
	"windshift/internal/testutils"
)

type commentFaultDB struct {
	database.Database
	fail string
	once sync.Once
}

func (d *commentFaultDB) fault(query string) error {
	var err error
	if d.fail != "" && strings.Contains(query, d.fail) {
		d.once.Do(func() {
			err = fmt.Errorf("injected %s failure", d.fail)
		})
	}
	return err
}

func (d *commentFaultDB) ExecWriteContext(ctx context.Context, query string, args ...any) (sql.Result, error) {
	if err := d.fault(query); err != nil {
		return nil, err
	}
	return d.Database.ExecWriteContext(ctx, query, args...)
}

func (d *commentFaultDB) BeginTx(ctx context.Context, opts *sql.TxOptions) (database.Tx, error) {
	if err := d.fault("begin tx"); err != nil {
		return nil, err
	}
	tx, err := d.Database.BeginTx(ctx, opts)
	if err != nil {
		return nil, err
	}
	return &commentFaultTx{Tx: tx, db: d}, nil
}

type commentFaultTx struct {
	database.Tx
	db *commentFaultDB
}

func (tx *commentFaultTx) ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error) {
	if err := tx.db.fault(query); err != nil {
		return nil, err
	}
	return tx.Tx.ExecContext(ctx, query, args...)
}

func (tx *commentFaultTx) Exec(query string, args ...any) (sql.Result, error) {
	if err := tx.db.fault(query); err != nil {
		return nil, err
	}
	return tx.Tx.Exec(query, args...)
}

func (tx *commentFaultTx) Commit() error {
	if err := tx.db.fault("commit tx"); err != nil {
		return errors.Join(err, tx.Tx.Rollback())
	}
	return tx.Tx.Commit()
}

type commentRemote struct {
	mu                      sync.Mutex
	posts, patches, threads int
	body                    string
	updated                 string
	failEdit                bool
}

func (r *commentRemote) ServeHTTP(w http.ResponseWriter, req *http.Request) {
	r.mu.Lock()
	defer r.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	path := strings.TrimPrefix(req.URL.Path, "/api/v1/repos/acme/widget")
	switch req.Method + " " + path {
	case "GET /issues":
		fmt.Fprint(w, `[]`)
	case "GET /issues/comments", "GET /issues/1/comments":
		if path == "/issues/1/comments" {
			r.threads++
		}
		if r.body == "" {
			fmt.Fprint(w, `[]`)
			return
		}
		_ = json.NewEncoder(w).Encode([]map[string]any{{
			"id": 901, "issue_url": "https://forgejo.test/acme/widget/issues/1", "body": r.body,
			"updated_at": r.updated, "user": map[string]string{"login": "alice"},
		}})
	case "POST /issues/1/comments", "PATCH /issues/comments/901":
		var payload struct{ Body string }
		if err := json.NewDecoder(req.Body).Decode(&payload); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		if req.Method == http.MethodPost {
			r.posts++
			w.WriteHeader(http.StatusCreated)
		} else {
			r.patches++
			if r.failEdit {
				http.Error(w, "edit failed", http.StatusServiceUnavailable)
				return
			}
		}
		r.body = payload.Body
		fmt.Fprint(w, `{"id":901}`)
	default:
		http.NotFound(w, req)
	}
}

func newCommentSyncTest(t *testing.T, fail string) (*commentFaultDB, *sso.SecretEncryption, *commentRemote) {
	t.Helper()
	remote := &commentRemote{updated: "2026-12-01T12:00:00Z"}
	server := httptest.NewServer(remote)
	t.Cleanup(server.Close)
	tdb := testutils.CreateTestDB(t, true)
	t.Cleanup(func() { _ = tdb.Close() })
	config := seedRepoCommentSyncConfig(t, tdb, "acme/widget", server.URL)
	issue := &Issue{ID: 1, Number: 1, Title: "Tracked issue", State: "open", URL: server.URL + "/acme/widget/issues/1", UpdatedAt: time.Now()}
	if err := NewIssueSyncService(tdb, nil).createItemFromIssueWithBackfill(t.Context(), config, issue, false); err != nil {
		t.Fatal(err)
	}
	enc := sso.NewSecretEncryption("repo-comment-test-secret-with-enough-length")
	token, err := enc.Encrypt("pat")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tdb.Exec("UPDATE workspace_scm_connections SET personal_access_token_encrypted = ? WHERE id = 1", token); err != nil {
		t.Fatal(err)
	}
	if _, err := tdb.Exec(`INSERT INTO users (id,email,username,first_name,last_name) VALUES (99,'author@test.local','author','Test','Author')`); err != nil {
		t.Fatal(err)
	}
	return &commentFaultDB{Database: tdb.Database, fail: fail}, enc, remote
}

type observedCommentSync struct {
	*IssueSyncService
	done          chan error
	skipImmediate bool
}

func (s *observedCommentSync) PushPendingComment(ctx context.Context, configID, commentID int) error {
	if s.skipImmediate {
		return nil
	}
	err := s.IssueSyncService.PushPendingComment(ctx, configID, commentID)
	s.done <- err
	return err
}

func (s *observedCommentSync) wait(t *testing.T) error {
	t.Helper()
	select {
	case err := <-s.done:
		return err
	case <-time.After(5 * time.Second):
		t.Fatal("missing delivery attempt")
		return nil
	}
}

func checkCommentStatus(t *testing.T, db database.Database, success bool) {
	t.Helper()
	var checkpoint sql.NullTime
	var lastErr sql.NullString
	if err := db.QueryRow("SELECT last_full_sync_at, last_sync_error FROM issue_sync_configs WHERE id = 1").Scan(&checkpoint, &lastErr); err != nil {
		t.Fatal(err)
	}
	if checkpoint.Valid != success || (lastErr.String == "") != success {
		t.Fatalf("checkpoint=%v last error=%q, want success=%t", checkpoint, lastErr.String, success)
	}
}

func TestCommentSyncFailureKeepsCheckpointAndRetries(t *testing.T) {
	t.Parallel()
	for _, fail := range []string{"begin tx", "INSERT INTO issue_sync_comments", "commit tx", "SET last_full_sync_at"} {
		t.Run(fail, func(t *testing.T) {
			db, enc, remote := newCommentSyncTest(t, fail)
			remote.body = "import once"
			svc := NewIssueSyncService(db, enc)
			if err := svc.SyncAll(t.Context()); err == nil || !strings.Contains(err.Error(), "injected") {
				t.Errorf("scheduled run did not report %s failure: %v", fail, err)
			}
			checkCommentStatus(t, db, false)
			if err := svc.TriggerSync(t.Context(), 1); err != nil {
				t.Fatal(err)
			}
			checkCommentStatus(t, db, true)
			var count int
			if err := db.QueryRow("SELECT COUNT(*) FROM comments WHERE item_id = 1").Scan(&count); err != nil || count != 1 {
				t.Fatalf("comments after retry = %d, %v", count, err)
			}
		})
	}
}

func TestCommentSyncRecoversRemoteCreateAfterTrackingFailure(t *testing.T) {
	t.Parallel()
	db, enc, remote := newCommentSyncTest(t, "INSERT INTO issue_sync_comments")
	svc := NewIssueSyncService(db, enc)
	svc.SetUserService(services.NewUserReadService(db))
	comments := services.NewCommentService(db)
	observer := &observedCommentSync{IssueSyncService: svc, done: make(chan error, 1)}
	comments.SetIssueSync(observer)
	created, err := comments.Create(services.CreateCommentParams{ItemID: 1, AuthorID: 99, Content: "publish once"})
	if err != nil {
		t.Fatal(err)
	}
	if err := observer.wait(t); err == nil || !strings.Contains(err.Error(), "injected") {
		t.Fatalf("tracking error = %v", err)
	}
	checkCommentStatus(t, db, false)
	restarted := NewIssueSyncService(db, enc)
	restarted.SetUserService(services.NewUserReadService(db))
	if err := restarted.TriggerSync(t.Context(), 1); err != nil {
		t.Fatal(err)
	}
	checkCommentStatus(t, db, true)
	var remoteID int64
	if err := db.QueryRow("SELECT github_comment_id FROM issue_sync_comments WHERE comment_id = ?", created.CommentID).Scan(&remoteID); err != nil || remoteID != 901 {
		t.Fatalf("recovered mapping = %d, %v", remoteID, err)
	}
	remote.mu.Lock()
	defer remote.mu.Unlock()
	if remote.posts != 1 || remote.threads != 1 || remote.patches != 0 || !strings.Contains(remote.body, "publish once") {
		t.Fatalf("posts = %d, threads = %d, edits = %d, body = %q", remote.posts, remote.threads, remote.patches, remote.body)
	}
}

func TestCommentSyncRetriesEditWithoutPostingAgain(t *testing.T) {
	t.Parallel()
	db, enc, remote := newCommentSyncTest(t, "")
	svc := NewIssueSyncService(db, enc)
	observer := &observedCommentSync{IssueSyncService: svc, done: make(chan error, 1)}
	comments := services.NewCommentService(db)
	comments.SetIssueSync(observer)
	created, err := comments.Create(services.CreateCommentParams{ItemID: 1, AuthorID: 99, Content: "original"})
	if err != nil {
		t.Fatal(err)
	}
	if err := observer.wait(t); err != nil {
		t.Fatal(err)
	}
	remote.mu.Lock()
	remote.failEdit = true
	remote.mu.Unlock()
	if _, err := comments.UpdateWithEffects(services.UpdateCommentParams{CommentID: int(created.CommentID), Content: "corrected"}); err != nil {
		t.Fatal(err)
	}
	if err := observer.wait(t); err == nil {
		t.Fatal("provider edit failure was lost")
	}
	checkCommentStatus(t, db, false)
	remote.mu.Lock()
	remote.failEdit = false
	remote.mu.Unlock()
	if err := svc.SyncAll(t.Context()); err != nil {
		t.Fatal(err)
	}
	checkCommentStatus(t, db, true)
	if err := svc.SyncAll(t.Context()); err != nil {
		t.Fatal(err)
	}
	remote.mu.Lock()
	defer remote.mu.Unlock()
	if remote.posts != 1 || remote.patches != 2 || remote.threads != 0 || !strings.Contains(remote.body, "corrected") {
		t.Fatalf("posts=%d edits=%d threads=%d body=%q", remote.posts, remote.patches, remote.threads, remote.body)
	}
}

func TestCommentSyncOutboxOnlyDeliversCurrentPublicComments(t *testing.T) {
	t.Parallel()
	db, enc, remote := newCommentSyncTest(t, "")
	// Upgrade a database that already has a linked issue, then restart with
	// unsent work and no in-memory delivery notifications.
	if _, err := db.Exec("DROP TABLE issue_comment_outbox"); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("DELETE FROM schema_migrations WHERE version = ?", "20261215_issue_comment_outbox"); err != nil {
		t.Fatal(err)
	}
	if err := db.Initialize(); err != nil {
		t.Fatal(err)
	}
	svc := NewIssueSyncService(db, enc)
	comments := services.NewCommentService(db)
	comments.SetIssueSync(&observedCommentSync{IssueSyncService: svc, skipImmediate: true})
	for _, params := range []services.CreateCommentParams{
		{ItemID: 1, AuthorID: 99, Content: "private", IsPrivate: true},
		{ItemID: 1, AuthorID: 99, Content: "suppressed", SuppressNotifications: true},
		{ItemID: 1, AuthorID: 99, Content: "deleted"},
		{ItemID: 1, AuthorID: 99, Content: "public"},
	} {
		created, err := comments.Create(params)
		if err != nil {
			t.Fatal(err)
		}
		id := int(created.CommentID)
		if params.Content == "deleted" {
			if err := comments.Delete(id); err != nil {
				t.Fatal(err)
			}
			continue
		}
		if _, err := comments.UpdateWithEffects(services.UpdateCommentParams{CommentID: id, Content: "edited " + params.Content}); err != nil {
			t.Fatal(err)
		}
	}
	if err := db.Initialize(); err != nil {
		t.Fatal(err)
	}
	restarted := NewIssueSyncService(db, enc)
	if err := restarted.SyncAll(t.Context()); err != nil {
		t.Fatal(err)
	}
	remote.mu.Lock()
	defer remote.mu.Unlock()
	if remote.posts != 1 || remote.patches != 0 || remote.threads != 0 || !strings.Contains(remote.body, "edited public") {
		t.Fatalf("posts=%d edits=%d threads=%d body=%q", remote.posts, remote.patches, remote.threads, remote.body)
	}
}

type pausedCommentPost struct {
	IssueProvider
	started chan struct{}
	release chan struct{}
}

func (p *pausedCommentPost) CreateIssueComment(ctx context.Context, _, _ string, _ int, _ string) (int64, error) {
	close(p.started)
	select {
	case <-ctx.Done():
		return 0, ctx.Err()
	case <-p.release:
		return 901, nil
	}
}

func TestCommentSyncOverlappingEditSurvivesCreateAcknowledgement(t *testing.T) {
	t.Parallel()
	db, enc, remote := newCommentSyncTest(t, "")
	svc := NewIssueSyncService(db, enc)
	comments := services.NewCommentService(db)
	comments.SetIssueSync(&observedCommentSync{IssueSyncService: svc, skipImmediate: true})
	created, err := comments.Create(services.CreateCommentParams{ItemID: 1, AuthorID: 99, Content: "first version"})
	if err != nil {
		t.Fatal(err)
	}
	id := int(created.CommentID)
	provider := &pausedCommentPost{started: make(chan struct{}), release: make(chan struct{})}
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	done := make(chan error, 1)
	go func() {
		done <- svc.deliverComment(ctx, provider, 1, id)
	}()
	select {
	case <-provider.started:
	case err := <-done:
		t.Fatalf("delivery exited before posting: %v", err)
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	if _, err := comments.UpdateWithEffects(services.UpdateCommentParams{CommentID: id, Content: "latest version"}); err != nil {
		t.Fatal(err)
	}
	second := NewIssueSyncService(db, enc)
	if err := second.PushPendingComment(ctx, 1, id); err != nil {
		t.Fatal(err)
	}
	close(provider.release)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if err := second.SyncAll(ctx); err != nil {
		t.Fatal(err)
	}
	remote.mu.Lock()
	defer remote.mu.Unlock()
	if remote.posts != 0 || remote.patches != 1 || !strings.Contains(remote.body, "latest version") {
		t.Fatalf("extra creates=%d edits=%d body=%q", remote.posts, remote.patches, remote.body)
	}
}

func TestCommentSyncStatusLockDoesNotSuppressFailedThread(t *testing.T) {
	t.Parallel()
	tdb := testutils.CreateTestDB(t, true)
	defer tdb.Close()
	config := seedRepoCommentSyncConfig(t, tdb, "acme/widget", "https://forgejo.test")
	issue := seedTrackedIssues(t, tdb, 1, time.Now())[0]
	if _, err := tdb.Exec("UPDATE issue_sync_items SET sync_lock = ? WHERE item_id = 1", true); err != nil {
		t.Fatal(err)
	}
	svc := NewIssueSyncService(tdb, nil)
	provider := &repoCommentFakeProvider{
		issueByNumber:  map[int]Issue{1: issue},
		threadErr:      errors.New("unavailable thread"),
		threadsByIssue: map[int][]IssueComment{1: {{ID: 8, Body: "missed edit", UpdatedAt: issue.UpdatedAt}}},
	}
	if err := svc.syncIssue(t.Context(), provider, config, "acme", "widget", &issue, true, false, true); !errors.Is(err, provider.threadErr) {
		t.Fatalf("thread error = %v", err)
	}
	provider.threadErr = nil
	if _, err := svc.syncConfig(t.Context(), provider, config, "acme/widget"); err != nil {
		t.Fatal(err)
	}
	if got := commentCount(t, tdb); got != 1 || provider.threadCalls() != 2 {
		t.Fatalf("comments = %d thread reads = %d", got, provider.threadCalls())
	}
}

func TestCommentSyncOutboxFailureRollsBackComment(t *testing.T) {
	t.Parallel()
	db, enc, _ := newCommentSyncTest(t, "INSERT INTO issue_comment_outbox")
	comments := services.NewCommentService(db)
	comments.SetIssueSync(NewIssueSyncService(db, enc))
	_, err := comments.Create(services.CreateCommentParams{ItemID: 1, AuthorID: 99, Content: "must be atomic"})
	if err == nil || !strings.Contains(err.Error(), "injected") {
		t.Fatalf("create error = %v", err)
	}
	var count int
	if err := db.QueryRow("SELECT COUNT(*) FROM comments WHERE item_id = 1").Scan(&count); err != nil || count != 0 {
		t.Fatalf("comments after failed enqueue = %d, %v", count, err)
	}
}

func TestCommentSyncEditRollbackAndDeletionTombstone(t *testing.T) {
	t.Parallel()
	for _, fail := range []string{"UPDATE issue_sync_comments", "UPDATE comments SET content"} {
		t.Run(fail, func(t *testing.T) {
			db, enc, remote := newCommentSyncTest(t, fail)
			svc := NewIssueSyncService(db, enc)
			remote.body = "original"
			if err := svc.SyncAll(t.Context()); err != nil {
				t.Fatal(err)
			}
			var id int
			var before time.Time
			if err := db.QueryRow(`SELECT comment_id, last_full_sync_at FROM issue_sync_comments, issue_sync_configs`).Scan(&id, &before); err != nil {
				t.Fatal(err)
			}
			remote.mu.Lock()
			remote.body, remote.updated = "edited", "2026-12-02T12:00:00Z"
			remote.mu.Unlock()
			if err := svc.TriggerSync(t.Context(), 1); err == nil || !strings.Contains(err.Error(), "injected") {
				t.Fatalf("edit failure = %v", err)
			}
			var body, lastErr string
			var after time.Time
			if err := db.QueryRow(`SELECT content, last_full_sync_at, last_sync_error FROM comments, issue_sync_configs WHERE comments.id = ?`, id).Scan(&body, &after, &lastErr); err != nil {
				t.Fatal(err)
			}
			if !after.Equal(before) || !strings.Contains(lastErr, "injected") || !strings.Contains(body, "original") {
				t.Fatalf("checkpoint %v -> %v, error=%q body=%q", before, after, lastErr, body)
			}
			if err := svc.SyncAll(t.Context()); err != nil {
				t.Fatal(err)
			}
			if err := db.QueryRow("SELECT content FROM comments WHERE id = ?", id).Scan(&body); err != nil || !strings.Contains(body, "edited") {
				t.Fatalf("retried body=%q, %v", body, err)
			}
			if err := services.NewCommentService(db).Delete(id); err != nil {
				t.Fatal(err)
			}
			remote.mu.Lock()
			remote.updated = "2026-12-03T12:00:00Z"
			remote.mu.Unlock()
			if err := svc.SyncAll(t.Context()); err != nil {
				t.Fatal(err)
			}
			var tombstones, comments int
			if err := db.QueryRow(`SELECT COUNT(*), (SELECT COUNT(*) FROM comments) FROM issue_sync_comments
				WHERE github_comment_id = 901 AND comment_id IS NULL`).Scan(&tombstones, &comments); err != nil || comments != 0 || tombstones != 1 {
				t.Fatalf("tombstones=%d comments=%d, %v", tombstones, comments, err)
			}
		})
	}
}
