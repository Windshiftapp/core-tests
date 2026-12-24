package services

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"windshift/internal/models"
	"windshift/internal/repository"
)

type captureReviewComments struct {
	calls  int
	params []CreateCommentParams
	err    error
}

func (c *captureReviewComments) CreateContext(_ context.Context, params CreateCommentParams) (*CreateCommentResult, error) {
	c.calls++
	c.params = append(c.params, params)
	if c.err != nil {
		return nil, c.err
	}
	return &CreateCommentResult{CommentID: int64(90 + c.calls), Comment: &models.Comment{ID: 90 + c.calls}}, nil
}

func seedReviewDispatch(t *testing.T, svc *AgentPRService, itemID, wsRepoID, actionID int, head, base string, runID int) {
	t.Helper()
	ctx := context.Background()
	if _, err := svc.db.Exec(`INSERT INTO agent_runs(id, workspace_id, item_id, status) VALUES (?, 1, ?, 'running')`, runID, itemID); err != nil {
		t.Fatalf("seed agent run: %v", err)
	}
	reviewID, created, err := svc.reviews.Reserve(ctx, &models.AgentPRReview{
		WorkspaceID: 1, ActionID: actionID, ExecutionLogID: 66, ItemID: itemID,
		WorkspaceRepositoryID: wsRepoID, RepoSlug: "acme/widget", PRNumber: 7,
		BaseSHA: base, HeadSHA: head,
	})
	if err != nil || !created {
		t.Fatalf("reserve review: id=%d created=%t err=%v", reviewID, created, err)
	}
	if err := svc.reviews.AttachRun(ctx, reviewID, runID); err != nil {
		t.Fatal(err)
	}
}

func TestAgentPRService_PostsRevisionScopedReviewOnce(t *testing.T) {
	svc, _, db, bindingID, wsRepoID, itemID, _, _ := newPRServiceTestStack(t)
	head := strings.Repeat("a", 40)
	base := strings.Repeat("b", 40)
	if _, err := db.Exec(`INSERT INTO item_scm_links(item_id, workspace_repository_id, link_type, external_id, state, head_sha, base_sha)
		VALUES (?, ?, 'pull_request', '7', 'open', ?, ?)`, itemID, wsRepoID, head, base); err != nil {
		t.Fatal(err)
	}
	seedReviewDispatch(t, svc, itemID, wsRepoID, 5, head, base, 44)
	comments := &captureReviewComments{}
	svc.SetCommentService(comments)
	info := PostRunInfo{
		RunID: 44, WorkspaceID: 1, ItemID: &itemID, BindingID: bindingID,
		Status: models.AgentRunStatusSucceeded, TriggeredByUserID: 1,
		Summary: "Finding: the nil check at handler.go:42 can panic. Impact: 500 on empty input.",
		Trigger: &models.RunTrigger{Kind: "review", Review: &models.ReviewRunSpec{
			ActionID: 5, ItemID: itemID, WorkspaceRepositoryID: wsRepoID, RepoSlug: "acme/widget",
			PRNumber: 7, PRTitle: "Tighten review flow", BaseSHA: base, HeadSHA: head,
		}},
	}
	svc.AfterRun(context.Background(), info)
	if comments.calls != 1 {
		t.Fatalf("comment calls = %d, want 1", comments.calls)
	}
	body := comments.params[0].Content
	for _, want := range []string{"acme/widget#7", head, base, "Finding: the nil check", "handler.go:42"} {
		if !strings.Contains(body, want) {
			t.Errorf("review body missing %q:\n%s", want, body)
		}
	}
	if strings.Contains(body, "Superseded") {
		t.Errorf("current review marked superseded:\n%s", body)
	}
	if comments.params[0].SuppressActionEvents != true || comments.params[0].SuppressNotifications != true || comments.params[0].IsPrivate != true {
		t.Errorf("review comment must be a private advisory and not re-trigger automation or mentions: %+v", comments.params[0])
	}

	// Retry/double delivery: the same review row and run cannot post again.
	svc.AfterRun(context.Background(), info)
	if comments.calls != 1 {
		t.Fatalf("duplicate review posted %d comments, want 1", comments.calls)
	}

	var status string
	var commentID int
	if err := db.QueryRow(`SELECT status, COALESCE(comment_id,0) FROM agent_pr_reviews WHERE action_id=5 AND item_id=? AND head_sha=?`, itemID, head).Scan(&status, &commentID); err != nil {
		t.Fatal(err)
	}
	if status != "posted" || commentID == 0 {
		t.Fatalf("review row status=%q comment=%d, want posted with comment", status, commentID)
	}
	var eventCount int
	if err := db.QueryRow(`SELECT COUNT(*) FROM agent_run_events WHERE run_id=44 AND type='review'`).Scan(&eventCount); err != nil {
		t.Fatal(err)
	}
	if eventCount != 1 {
		t.Fatalf("review events = %d, want 1", eventCount)
	}
}

func TestAgentPRService_MarksReviewSupersededWhenHeadMoved(t *testing.T) {
	svc, _, db, bindingID, wsRepoID, itemID, _, _ := newPRServiceTestStack(t)
	reviewed := strings.Repeat("c", 40)
	newHead := strings.Repeat("d", 40)
	base := strings.Repeat("e", 40)
	if _, err := db.Exec(`INSERT INTO item_scm_links(item_id, workspace_repository_id, link_type, external_id, state, head_sha, base_sha)
		VALUES (?, ?, 'pull_request', '7', 'open', ?, ?)`, itemID, wsRepoID, newHead, base); err != nil {
		t.Fatal(err)
	}
	seedReviewDispatch(t, svc, itemID, wsRepoID, 6, reviewed, base, 45)
	comments := &captureReviewComments{}
	svc.SetCommentService(comments)
	svc.AfterRun(context.Background(), PostRunInfo{
		RunID: 45, WorkspaceID: 1, ItemID: &itemID, BindingID: bindingID,
		Status: models.AgentRunStatusSucceeded, TriggeredByUserID: 1, Summary: "No findings.",
		Trigger: &models.RunTrigger{Kind: "review", Review: &models.ReviewRunSpec{
			ActionID: 6, ItemID: itemID, WorkspaceRepositoryID: wsRepoID, RepoSlug: "acme/widget",
			PRNumber: 7, BaseSHA: base, HeadSHA: reviewed,
		}},
	})
	if comments.calls != 1 {
		t.Fatalf("comment calls = %d, want 1", comments.calls)
	}
	body := comments.params[0].Content
	if !strings.Contains(body, "Superseded") || !strings.Contains(body, newHead) || !strings.Contains(body, reviewed) {
		t.Fatalf("expected superseded review naming old and new heads:\n%s", body)
	}
	if !strings.Contains(body, "No findings.") {
		t.Fatalf("review findings missing:\n%s", body)
	}
}

func TestAgentPRService_FailedReviewReportsIncomplete(t *testing.T) {
	svc, _, db, bindingID, wsRepoID, itemID, _, _ := newPRServiceTestStack(t)
	head := strings.Repeat("f", 40)
	base := strings.Repeat("1", 40)
	if _, err := db.Exec(`INSERT INTO item_scm_links(item_id, workspace_repository_id, link_type, external_id, state, head_sha, base_sha)
		VALUES (?, ?, 'pull_request', '7', 'open', ?, ?)`, itemID, wsRepoID, head, base); err != nil {
		t.Fatal(err)
	}
	seedReviewDispatch(t, svc, itemID, wsRepoID, 7, head, base, 46)
	comments := &captureReviewComments{}
	svc.SetCommentService(comments)
	svc.AfterRun(context.Background(), PostRunInfo{
		RunID: 46, WorkspaceID: 1, ItemID: &itemID, BindingID: bindingID,
		Status: models.AgentRunStatusFailed, Error: "runner exited before finishing", TriggeredByUserID: 1,
		Trigger: &models.RunTrigger{Kind: "review", Review: &models.ReviewRunSpec{
			ActionID: 7, ItemID: itemID, WorkspaceRepositoryID: wsRepoID, RepoSlug: "acme/widget",
			PRNumber: 7, BaseSHA: base, HeadSHA: head,
		}},
	})
	if comments.calls != 1 {
		t.Fatalf("comment calls = %d, want 1", comments.calls)
	}
	body := comments.params[0].Content
	if !strings.Contains(body, "could not complete") || !strings.Contains(body, "incomplete coverage") || !strings.Contains(body, "runner exited") {
		t.Fatalf("failed review body = %s", body)
	}
}

func TestAgentPRService_ReviewFailureDoesNotFallBackToPRCreation(t *testing.T) {
	svc, _, db, bindingID, wsRepoID, itemID, calls, _ := newPRServiceTestStack(t)
	head := strings.Repeat("2", 40)
	base := strings.Repeat("3", 40)
	if _, err := db.Exec(`INSERT INTO item_scm_links(item_id, workspace_repository_id, link_type, external_id, state, head_sha, base_sha)
		VALUES (?, ?, 'pull_request', '7', 'open', ?, ?)`, itemID, wsRepoID, head, base); err != nil {
		t.Fatal(err)
	}
	seedReviewDispatch(t, svc, itemID, wsRepoID, 8, head, base, 47)
	comments := &captureReviewComments{err: errors.New("comment post failed")}
	svc.SetCommentService(comments)
	svc.AfterRun(context.Background(), PostRunInfo{
		RunID: 47, WorkspaceID: 1, ItemID: &itemID, BindingID: bindingID,
		Status: models.AgentRunStatusSucceeded, Branch: "agent-runs/run-47", BaseCommit: head,
		TriggeredByUserID: 1,
		Trigger: &models.RunTrigger{Kind: "review", Review: &models.ReviewRunSpec{
			ActionID: 8, ItemID: itemID, WorkspaceRepositoryID: wsRepoID, RepoSlug: "acme/widget",
			PRNumber: 7, BaseSHA: base, HeadSHA: head,
		}},
	})
	if comments.calls != 1 {
		t.Fatalf("review comment attempts = %d, want 1", comments.calls)
	}
	if got := *calls; got != 0 {
		t.Fatalf("review run opened %d fresh PRs, want 0", got)
	}
}

func TestAgentPRService_ReviewRequiresCommentService(t *testing.T) {
	svc, _, db, bindingID, wsRepoID, itemID, _, _ := newPRServiceTestStack(t)
	head := strings.Repeat("4", 40)
	base := strings.Repeat("5", 40)
	if _, err := db.Exec(`INSERT INTO item_scm_links(item_id, workspace_repository_id, link_type, external_id, state, head_sha, base_sha)
		VALUES (?, ?, 'pull_request', '7', 'open', ?, ?)`, itemID, wsRepoID, head, base); err != nil {
		t.Fatal(err)
	}
	seedReviewDispatch(t, svc, itemID, wsRepoID, 9, head, base, 48)
	svc.AfterRun(context.Background(), PostRunInfo{
		RunID: 48, WorkspaceID: 1, ItemID: &itemID, BindingID: bindingID, Status: models.AgentRunStatusSucceeded,
		TriggeredByUserID: 1,
		Trigger: &models.RunTrigger{Kind: "review", Review: &models.ReviewRunSpec{
			ActionID: 9, ItemID: itemID, WorkspaceRepositoryID: wsRepoID, RepoSlug: "acme/widget",
			PRNumber: 7, BaseSHA: base, HeadSHA: head,
		}},
	})
	var status, lastError string
	if err := db.QueryRow(`SELECT status, COALESCE(last_error,'') FROM agent_pr_reviews WHERE action_id=9 AND item_id=? AND head_sha=?`, itemID, head).Scan(&status, &lastError); err != nil {
		t.Fatal(err)
	}
	if status != "failed" || !strings.Contains(lastError, "comment service") {
		t.Fatalf("review row status=%q error=%q, want failed comment-service reason", status, lastError)
	}
}

func TestAgentPRReviewRepository_RecoversInterruptedDispatches(t *testing.T) {
	svc, _, db, _, wsRepoID, itemID, _, _ := newPRServiceTestStack(t)
	ctx := context.Background()
	head := strings.Repeat("6", 40)
	base := strings.Repeat("7", 40)
	reviewID, created, err := svc.reviews.Reserve(ctx, &models.AgentPRReview{
		WorkspaceID: 1, ActionID: 20, ItemID: itemID, WorkspaceRepositoryID: wsRepoID,
		RepoSlug: "acme/widget", PRNumber: 7, BaseSHA: base, HeadSHA: head,
	})
	if err != nil || !created {
		t.Fatalf("reserve: id=%d created=%t err=%v", reviewID, created, err)
	}
	// Simulate a crash after reservation but before the run was enqueued.
	if _, err := db.Exec(`UPDATE agent_pr_reviews SET updated_at='2000-01-01 00:00:00' WHERE id=?`, reviewID); err != nil {
		t.Fatal(err)
	}
	released, err := svc.reviews.ReleaseStale(ctx, reviewID, time.Now().UTC().Add(-5*time.Minute))
	if err != nil || !released {
		t.Fatalf("ReleaseStale released=%t err=%v", released, err)
	}
	if row, err := svc.reviews.Load(ctx, &models.ReviewRunSpec{ActionID: 20, ItemID: itemID, WorkspaceRepositoryID: wsRepoID, PRNumber: 7, HeadSHA: head}); err != nil || row != nil {
		t.Fatalf("stale row still present: row=%+v err=%v", row, err)
	}

	// A comment written before the ledger update is adopted, not duplicated.
	reviewID, created, err = svc.reviews.Reserve(ctx, &models.AgentPRReview{
		WorkspaceID: 1, ActionID: 20, ItemID: itemID, WorkspaceRepositoryID: wsRepoID,
		RepoSlug: "acme/widget", PRNumber: 7, BaseSHA: base, HeadSHA: head,
	})
	if err != nil || !created {
		t.Fatalf("re-reserve: id=%d created=%t err=%v", reviewID, created, err)
	}
	reviewRow, err := svc.reviews.Load(ctx, &models.ReviewRunSpec{ActionID: 20, ItemID: itemID, WorkspaceRepositoryID: wsRepoID, PRNumber: 7, HeadSHA: head})
	if err != nil || reviewRow == nil {
		t.Fatalf("load review marker: row=%+v err=%v", reviewRow, err)
	}
	if _, err := db.Exec(`INSERT INTO comments(item_id, author_id, content) VALUES (?, 1, ?)`, itemID, fmt.Sprintf("review body\n\n<!-- windshift-pr-review:%s -->", reviewRow.Marker)); err != nil {
		t.Fatal(err)
	}
	commentID, err := svc.reviews.CommentForReview(ctx, itemID, reviewID, 1)
	if err != nil || commentID == 0 {
		t.Fatalf("CommentForReview id=%d err=%v", commentID, err)
	}
	if err := svc.reviews.Complete(ctx, reviewID, commentID); err != nil {
		t.Fatal(err)
	}
	// A newer comment quoting the advisory source must not replace the ledger's
	// recorded comment.
	if _, err := db.Exec(`INSERT INTO comments(item_id, author_id, content) VALUES (?, 1, ?)`, itemID, fmt.Sprintf("quoting\n\n<!-- windshift-pr-review:%s -->", reviewRow.Marker)); err != nil {
		t.Fatal(err)
	}
	if got, err := svc.reviews.CommentForReview(ctx, itemID, reviewID, 1); err != nil || got != commentID {
		t.Fatalf("CommentForReview after quote = %d err=%v, want recorded %d", got, err, commentID)
	}
	row, err := svc.reviews.Load(ctx, &models.ReviewRunSpec{ActionID: 20, ItemID: itemID, WorkspaceRepositoryID: wsRepoID, PRNumber: 7, HeadSHA: head})
	if err != nil || row == nil || row.Status != "posted" || row.CommentID == nil || *row.CommentID != commentID {
		t.Fatalf("adopted row = %+v err=%v", row, err)
	}

	// A succeeded run whose post-run hook never posted is also recoverable.
	succeededHead := strings.Repeat("8", 40)
	succeededID, created, err := svc.reviews.Reserve(ctx, &models.AgentPRReview{
		WorkspaceID: 1, ActionID: 21, ItemID: itemID, WorkspaceRepositoryID: wsRepoID,
		RepoSlug: "acme/widget", PRNumber: 7, BaseSHA: base, HeadSHA: succeededHead,
	})
	if err != nil || !created {
		t.Fatalf("reserve succeeded review: id=%d created=%t err=%v", succeededID, created, err)
	}
	runID, err := repository.NewAgentRunRepository(db).Insert(ctx, &models.AgentRun{
		WorkspaceID: 1, ItemID: &itemID, Status: models.AgentRunStatusSucceeded,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.reviews.AttachRun(ctx, succeededID, runID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`UPDATE agent_pr_reviews SET updated_at='2000-01-01 00:00:00' WHERE id=?`, succeededID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`UPDATE agent_runs SET ended_at='2000-01-01 00:00:00' WHERE id=?`, runID); err != nil {
		t.Fatal(err)
	}
	released, err = svc.reviews.ReleaseStale(ctx, succeededID, time.Now().UTC().Add(-5*time.Minute))
	if err != nil || !released {
		t.Fatalf("ReleaseStale succeeded run released=%t err=%v", released, err)
	}
}

func TestRunService_CompleteReviewCancellationPostsOnce(t *testing.T) {
	svc, _, db, bindingID, wsRepoID, itemID, _, _ := newPRServiceTestStack(t)
	ctx := context.Background()
	head := strings.Repeat("9", 40)
	base := strings.Repeat("a", 40)
	if _, err := db.Exec(`INSERT INTO item_scm_links(item_id, workspace_repository_id, link_type, external_id, state, head_sha, base_sha)
		VALUES (?, ?, 'pull_request', '7', 'open', ?, ?)`, itemID, wsRepoID, head, base); err != nil {
		t.Fatal(err)
	}
	reviewID, created, err := svc.reviews.Reserve(ctx, &models.AgentPRReview{
		WorkspaceID: 1, ActionID: 30, ItemID: itemID, WorkspaceRepositoryID: wsRepoID,
		RepoSlug: "acme/widget", PRNumber: 7, BaseSHA: base, HeadSHA: head, AuthorUserID: 2,
	})
	if err != nil || !created {
		t.Fatalf("reserve: id=%d created=%t err=%v", reviewID, created, err)
	}
	runRepo := repository.NewAgentRunRepository(db)
	binding := bindingID
	runID, err := runRepo.Insert(ctx, &models.AgentRun{
		WorkspaceID: 1, ItemID: &itemID, BindingID: &binding, Status: models.AgentRunStatusQueued,
		Trigger: &models.RunTrigger{Kind: "review", Review: &models.ReviewRunSpec{
			ActionID: 30, ItemID: itemID, WorkspaceRepositoryID: wsRepoID, RepoSlug: "acme/widget",
			PRNumber: 7, BaseSHA: base, HeadSHA: head,
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.reviews.AttachRun(ctx, reviewID, runID); err != nil {
		t.Fatal(err)
	}
	comments := &captureReviewComments{}
	svc.SetCommentService(comments)
	runs, err := NewRunService(runRepo, RunServiceOptions{PostRunHook: svc, Logger: silentLogger(t)})
	if err != nil {
		t.Fatal(err)
	}
	runs.CompleteReviewCancellation(ctx, runID, "canceled while queued")
	if comments.calls != 1 {
		t.Fatalf("cancellation comments = %d, want 1", comments.calls)
	}
	body := comments.params[0].Content
	if !strings.Contains(body, "canceled") || !strings.Contains(body, head) || !comments.params[0].IsPrivate {
		t.Fatalf("cancellation advisory = %+v", comments.params[0])
	}
	runs.CompleteReviewCancellation(ctx, runID, "canceled while queued")
	if comments.calls != 1 {
		t.Fatalf("duplicate cancellation posted %d comments", comments.calls)
	}
}

func TestAgentPRReviewRepository_CommentRecoveryUsesDispatchAuthor(t *testing.T) {
	svc, _, db, _, wsRepoID, itemID, _, _ := newPRServiceTestStack(t)
	ctx := context.Background()
	head := strings.Repeat("b", 40)
	base := strings.Repeat("c", 40)
	reviewID, created, err := svc.reviews.Reserve(ctx, &models.AgentPRReview{
		WorkspaceID: 1, ActionID: 31, ItemID: itemID, WorkspaceRepositoryID: wsRepoID,
		RepoSlug: "acme/widget", PRNumber: 7, BaseSHA: base, HeadSHA: head, AuthorUserID: 2,
	})
	if err != nil || !created {
		t.Fatalf("reserve: id=%d created=%t err=%v", reviewID, created, err)
	}
	row, err := svc.reviews.Load(ctx, &models.ReviewRunSpec{ActionID: 31, ItemID: itemID, WorkspaceRepositoryID: wsRepoID, PRNumber: 7, HeadSHA: head})
	if err != nil || row == nil {
		t.Fatalf("load review: row=%+v err=%v", row, err)
	}
	result, err := db.Exec(`INSERT INTO comments(item_id, author_id, content) VALUES (?, 2, ?)`, itemID, fmt.Sprintf("agent A review\n\n<!-- windshift-pr-review:%s -->", row.Marker))
	if err != nil {
		t.Fatal(err)
	}
	commentID64, _ := result.LastInsertId()
	// The current action now selects agent B (author 3); recovery must still
	// adopt the comment agent A wrote when the review was dispatched.
	got, err := svc.reviews.CommentForReview(ctx, itemID, reviewID, 3)
	if err != nil || got != int(commentID64) {
		t.Fatalf("CommentForReview after binding switch = %d err=%v, want %d", got, err, commentID64)
	}
	if err := svc.reviews.Complete(ctx, reviewID, got); err != nil {
		t.Fatal(err)
	}
	if recovered, err := svc.reviews.CommentForReview(ctx, itemID, reviewID, 3); err != nil || recovered != got {
		t.Fatalf("recorded comment = %d err=%v, want %d", recovered, err, got)
	}
}
