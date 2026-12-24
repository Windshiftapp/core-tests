//go:build test

package scm

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"windshift/internal/services"
	"windshift/internal/sso"
	"windshift/internal/testutils"
)

const scaleIssues = 5000

type syncFeedRow struct {
	ID       int       `json:"id"`
	Number   int       `json:"number,omitempty"`
	Title    string    `json:"title,omitempty"`
	State    string    `json:"state,omitempty"`
	Body     string    `json:"body"`
	URL      string    `json:"html_url,omitempty"`
	IssueURL string    `json:"issue_url,omitempty"`
	PR       *struct{} `json:"pull_request,omitempty"`
	Created  time.Time `json:"created_at"`
	Updated  time.Time `json:"updated_at"`
}

type syncFeedCounts struct {
	issues, comments, emptyComments, details, threads, version int
}

type syncFeed struct {
	mu               sync.Mutex
	issues, comments []syncFeedRow
	maxResponseItems int
	link, total      bool
	calls            syncFeedCounts
	// Called under mu. Tests may mutate later rows or return an HTTP failure.
	beforePage func(stream string, page int) int
}

func newSyncFeed(n, limit, commentsPerIssue int, mixed bool) *syncFeed {
	f := &syncFeed{maxResponseItems: limit}
	old := time.Date(2001, 1, 1, 0, 0, 0, 0, time.UTC)
	for number := 1; number <= n; number++ {
		url := fmt.Sprintf("https://example.org/acme/widget/issues/%d", number)
		f.issues = append(f.issues, syncFeedRow{ID: number, Number: number, Title: fmt.Sprintf("Issue %d", number), State: "open", Body: "body", URL: url, Created: old, Updated: old})
		for range commentsPerIssue {
			id := len(f.comments) + 1
			f.comments = append(f.comments, syncFeedRow{ID: id, Body: fmt.Sprintf("Comment %d", id), IssueURL: url, Created: old, Updated: old})
		}
		if mixed && number == limit-1 {
			for i := 1; i <= limit+1; i++ {
				f.issues = append(f.issues, syncFeedRow{ID: n + i, Number: n + i, Title: "Pull request", State: "open", PR: &struct{}{}, Created: old, Updated: old})
			}
		}
	}
	if mixed && commentsPerIssue > 0 {
		f.comments = append(f.comments, syncFeedRow{ID: len(f.comments) + 1, IssueURL: fmt.Sprintf("https://example.org/acme/widget/issues/%d", n+1), Body: "Untracked", Created: old, Updated: old})
	}
	return f
}

func (f *syncFeed) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	path := strings.TrimPrefix(r.URL.Path, "/api/v1")
	stream := strings.TrimPrefix(path, "/repos/acme/widget/")
	rows := f.issues
	switch stream {
	case "/api/forgejo/v1/version":
		f.calls.version++
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"version":"12.0.0"}`))
		return
	case "issues":
		f.calls.issues++
	case "issues/comments":
		f.calls.comments++
		rows = f.comments
	default:
		if strings.HasSuffix(stream, "/comments") {
			f.calls.threads++
		} else {
			f.calls.details++
		}
		http.NotFound(w, r)
		return
	}
	q := r.URL.Query()
	page, _ := strconv.Atoi(q.Get("page"))
	size, _ := strconv.Atoi(q.Get("per_page"))
	if path != r.URL.Path {
		size, _ = strconv.Atoi(q.Get("limit"))
	}
	if r.Method != "GET" || page < 1 || size < 1 || size > 100 {
		http.Error(w, "bad listing", http.StatusBadRequest)
		return
	}
	if f.beforePage != nil {
		if status := f.beforePage(stream, page); status != 0 {
			w.WriteHeader(status)
			return
		}
	}
	if raw := q.Get("since"); raw != "" {
		since, err := time.Parse(time.RFC3339, raw)
		if err != nil {
			http.Error(w, "bad since", http.StatusBadRequest)
			return
		}
		var changed []syncFeedRow
		for _, row := range rows {
			if row.Updated.After(since) {
				changed = append(changed, row)
			}
		}
		rows = changed
	}
	size = min(size, f.maxResponseItems)
	start := min(len(rows), (page-1)*size)
	end := min(len(rows), start+size)
	if f.total {
		w.Header().Set("X-Total-Count", strconv.Itoa(len(rows)))
	}
	if f.link {
		if end < len(rows) {
			w.Header().Set("Link", fmt.Sprintf(`<%s?page=%d>; rel="next"`, r.URL.Path, page+1))
		} else if page > 1 {
			w.Header().Set("Link", fmt.Sprintf(`<%s?page=%d>; rel="prev"`, r.URL.Path, page-1))
		}
	}
	w.Header().Set("Content-Type", "application/json")
	if start == end {
		if stream == "issues/comments" {
			f.calls.emptyComments++
		}
		_, _ = w.Write([]byte("[]"))
		return
	}
	_ = json.NewEncoder(w).Encode(rows[start:end])
}

func (f *syncFeed) takeCounts() syncFeedCounts {
	f.mu.Lock()
	defer f.mu.Unlock()
	counts := f.calls
	f.calls = syncFeedCounts{}
	return counts
}

func (f *syncFeed) editOldRows(updated time.Time) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.issues[0].Updated, f.issues[0].Title = updated, "Edited issue"
	f.comments[2].Updated, f.comments[2].Body = updated, "Edited comment"
}

func TestIssueSyncScale(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, provider     string
		limit, density     int
		mixed, link, total bool
	}{
		{"GitHub", "github", 100, 0, false, false, false},
		{"GitHubDense", "github", 100, 2, true, true, false},
		{"Forgejo", "gitea", 37, 0, true, false, true},
		{"ForgejoDense", "gitea", 37, 2, true, true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			feed := newSyncFeed(scaleIssues, tc.limit, tc.density, tc.mixed)
			feed.link, feed.total = tc.link, tc.total
			server := httptest.NewServer(feed)
			t.Cleanup(server.Close)
			db := testutils.CreateTestDB(t, true)
			t.Cleanup(func() { _ = db.Close() })
			cfg := seedRepoCommentSyncConfig(t, db, "acme/widget", server.URL)
			enc := sso.NewSecretEncryption("scale-test-secret-with-enough-length")
			token, err := enc.Encrypt("pat")
			if err != nil {
				t.Fatal(err)
			}
			if _, err = db.Exec("UPDATE workspace_scm_connections SET personal_access_token_encrypted = ? WHERE id = 1", token); err != nil {
				t.Fatal(err)
			}
			if _, err = db.Exec("UPDATE scm_providers SET provider_type = ? WHERE id = 1", tc.provider); err != nil {
				t.Fatal(err)
			}
			count := testutils.CountStatements(db)
			svc := NewIssueSyncService(count, enc)
			svc.SetUserService(services.NewUserReadService(count))
			ctx := t.Context()
			phase := func(name string, issues, comments, reads, writes int, work func() error) {
				t.Helper()
				count.ResetQueries()
				start := time.Now()
				err := work()
				elapsed := time.Since(start)
				calls := feed.takeCounts()
				sqlWrites := count.WriteTexts()
				itemReads, commentReads := 0, 0
				for _, q := range count.QueryTexts() {
					sql := strings.ToLower(strings.Join(strings.Fields(q), " "))
					// A single join can still visit all 5,000 links for an empty
					// outbox. Each queued row should use the mapping's primary key.
					if strings.Contains(sql, "from issue_comment_outbox ") {
						if name == "idle" {
							plan := testutils.ExplainRead(t, db, q, cfg.ID, 0)
							if !strings.Contains(plan, "SEARCH m USING INTEGER PRIMARY KEY") && !strings.Contains(plan, "issue_sync_items_pkey") {
								t.Errorf("outbox does not look up individual issue links:\n%s", plan)
							}
						}
						continue
					}
					if strings.Contains(sql, "from issue_sync_items ") {
						itemReads++
						if name == "idle" && strings.Contains(sql, "comment_backfill_pending") {
							plan := testutils.ExplainRead(t, db, q, cfg.ID, 0)
							if !strings.Contains(plan, "idx_issue_sync_items_pending_backfill") {
								t.Errorf("pending backfills scan unrelated links:\n%s", plan)
							}
						}
						if name == "settings" {
							if !strings.Contains(sql, "count(*)") && !strings.Contains(sql, " limit ") {
								t.Errorf("settings: unbounded page: %s", sql)
							}
						} else if !strings.Contains(sql, "github_issue_number in (") && !strings.Contains(sql, "github_issue_number = ?") && !strings.HasSuffix(sql, "and comment_backfill_pending and id > ? order by id limit 10") {
							t.Errorf("%s: unbounded link read: %s", name, sql)
						}
					}
					if strings.Contains(sql, "from issue_sync_comments ") {
						commentReads++
						if !strings.Contains(sql, "github_comment_id =") && !strings.Contains(sql, "github_comment_id in (") {
							t.Errorf("%s: unbounded comment link read: %s", name, sql)
						}
					}
				}
				t.Logf("%s %s: %v HTTP=%+v SQL reads=%d writes=%d tracking=%d/%d", db.GetDriverName(), name, elapsed, calls, count.Queries(), len(sqlWrites), itemReads, commentReads)
				if err != nil {
					t.Fatalf("%s: %.500s", name, err)
				}
				if calls.issues > issues || calls.comments > comments || calls.emptyComments > 1 || calls.details != 0 || calls.threads != 0 || (issues > 0 && calls.issues == 0) || (comments > 0 && calls.comments == 0) {
					t.Errorf("%s: unexpected HTTP counts %+v, budget %d/%d listings", name, calls, issues, comments)
				}
				if calls.version > 1 || (calls.version != 0 && (tc.provider != "gitea" || calls.comments == calls.emptyComments)) {
					t.Errorf("%s: unexpected Forgejo version probes: %d", name, calls.version)
				}
				// One link lookup per nonempty page plus the indexed backfill
				// check. Settings reads the count for each endpoint and one page.
				maxItemReads := calls.issues + calls.comments - calls.emptyComments + 1
				if name == "settings" {
					maxItemReads = 3
				}
				if itemReads > maxItemReads || commentReads > calls.comments-calls.emptyComments {
					t.Errorf("%s: tracking reads %d/%d exceed page budgets", name, itemReads, commentReads)
				}
				if count.Queries() > int64(reads) || len(sqlWrites) > writes {
					t.Errorf("%s: SQL exceeds %d reads / %d writes", name, reads, writes)
				}
				if name == "idle" || name == "replay" {
					for _, q := range sqlWrites {
						if !strings.HasPrefix(strings.TrimSpace(q), "UPDATE issue_sync_configs ") {
							t.Fatalf("%s: unexpected write: %s", name, q)
						}
					}
				}
			}
			run := func() error { return svc.TriggerSync(ctx, cfg.ID) }
			// Only a full final page or a total-only server with a short
			// final page can require an extra request to prove exhaustion.
			pages := func(rows int) int {
				if rows == 0 {
					return 1
				}
				if tc.total && !tc.link {
					return (rows+tc.limit-1)/tc.limit + 1
				}
				return rows/tc.limit + 1
			}
			// Include canonical item creation (including PostgreSQL locks),
			// history, events and activity. Tracking has its own per-page cap.
			phase("cold", pages(len(feed.issues)), pages(len(feed.comments)), scaleIssues*22+len(feed.comments)*2, scaleIssues*6+len(feed.comments)*6, run)
			if got := commentCount(t, db); got != scaleIssues*tc.density {
				t.Fatalf("imported %d comments", got)
			}
			var checkpoint time.Time
			phase("settings", 0, 0, 8, 0, func() error {
				config, err := svc.GetSyncConfigForWorkspace(ctx, cfg.WorkspaceID)
				if err != nil {
					return err
				}
				if config == nil || config.SyncedItemCount != scaleIssues || config.LastFullSyncAt == nil {
					return fmt.Errorf("unexpected config: %+v", config)
				}
				checkpoint = *config.LastFullSyncAt
				if _, err = svc.GetWebhookState(ctx, config.WorkspaceRepositoryID); err != nil {
					return err
				}
				// The items handler resolves its workspace independently of status.
				config, err = svc.GetSyncConfigForWorkspace(ctx, cfg.WorkspaceID)
				if err != nil {
					return err
				}
				links, err := svc.GetSyncedItems(ctx, config, 25, 0)
				if err != nil {
					return err
				}
				if len(links) != 25 || links[0].GitHubIssueNumber != 1 || links[24].GitHubIssueNumber != 25 {
					t.Errorf("first page returned %d links, want issues 1-25", len(links))
				}
				return nil
			})
			phase("idle", 1, 1, 10, 1, run)
			if tc.density == 0 {
				return
			}
			// The idle run advanced the checkpoint beyond the cold import's start.
			feed.editOldRows(time.Now().UTC())
			phase("edit", 1, 1, 22, 9, run)
			var title, body string
			if err := db.QueryRow(`SELECT i.title, c.content FROM items i JOIN issue_sync_items a ON a.item_id=i.id
				JOIN issue_sync_items b ON b.issue_sync_config_id=a.issue_sync_config_id
				JOIN issue_sync_comments sc ON sc.issue_sync_item_id=b.id JOIN comments c ON c.id=sc.comment_id
				WHERE a.github_issue_number=1 AND b.github_issue_number=2 AND sc.github_comment_id=3`).Scan(&title, &body); err != nil {
				t.Fatal(err)
			}
			if title != "Edited issue" || !strings.HasSuffix(body, "\n\nEdited comment") {
				t.Fatalf("edit not applied: %q / %q", title, body)
			}
			var changedIssues, changedComments int
			if err := db.QueryRow(`SELECT
				(SELECT COUNT(*) FROM issue_sync_items WHERE last_github_updated_at > ?),
				(SELECT COUNT(*) FROM issue_sync_comments WHERE github_updated_at > ?)`, checkpoint, checkpoint).Scan(&changedIssues, &changedComments); err != nil {
				t.Fatal(err)
			}
			if changedIssues != 1 || changedComments != 1 {
				t.Fatalf("changed %d issues and %d comments, want 1 each", changedIssues, changedComments)
			}
			phase("replay", 1, 1, 13, 1, run)
		})
	}
}
