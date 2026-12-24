//go:build test

package services_test

import (
	"fmt"
	"testing"
	"time"

	"windshift/internal/services"
	"windshift/internal/testutils"
	"windshift/internal/testutils/factory"
)

func TestCommentBatchFetchesApprovalDecisionsOnce(t *testing.T) {
	env := newCommentFeedEnv(t)
	counting := testutils.CountQueries(env.db)
	service := services.NewCommentService(counting)
	f := factory.NewTestFactory(env.db)
	workspaceID := workspaceIDForBatchTest(t, env)
	ids := []int{env.itemID}
	for i := 0; i < 8; i++ {
		itemID, err := f.CreateItem(factory.CreateItemOpts{
			WorkspaceID: workspaceID,
			Title:       fmt.Sprintf("Batch comment item %d", i),
		})
		if err != nil {
			t.Fatalf("create item %d: %v", i, err)
		}
		ids = append(ids, itemID)
		base := time.Date(2026, time.September, 11, 12, 0, 0, 0, time.UTC).Add(time.Duration(i) * time.Minute)
		addBatchComment(t, env, services.NewCommentService(env.db), itemID, fmt.Sprintf("comment-%d", i), base)
	}

	counting.ResetQueries()
	pages, err := service.GetFeedByItemIDs(ids, false, services.CommentFeedOptions{Limit: 10})
	if err != nil {
		t.Fatalf("GetFeedByItemIDs: %v", err)
	}
	if len(pages) != len(ids) {
		t.Fatalf("pages = %d, want %d", len(pages), len(ids))
	}
	if got := counting.CountQueriesContaining("FROM approval_decisions"); got != 1 {
		t.Fatalf("approval decision queries = %d, want 1 independent of item count", got)
	}
	if got := counting.CountQueriesContaining("approval_requests ar"); got != 1 {
		t.Fatalf("approval request queries = %d, want 1 independent of item count", got)
	}
}

func TestCommentBatchTieBreakOrdersHumanBeforeApprovalIDs(t *testing.T) {
	env := newCommentFeedEnv(t)
	base := time.Date(2026, time.September, 11, 13, 0, 0, 0, time.UTC)
	env.addApprovalFeedRow(t, "approval-2", base)
	var requestID int
	if err := env.db.QueryRow(`SELECT id FROM approval_requests WHERE item_id = ?`, env.itemID).Scan(&requestID); err != nil {
		t.Fatal(err)
	}
	if _, err := env.db.ExecWrite(`UPDATE approval_decisions SET id = 2 WHERE approval_request_id = ?`, requestID); err != nil {
		t.Fatal(err)
	}
	if _, err := env.db.ExecWrite(`
		INSERT INTO approval_decisions (id, approval_request_id, actor_user_id, decision, comment, created_at)
		VALUES (7, ?, ?, 'approve', 'approval-7', ?)
	`, requestID, env.userID, base); err != nil {
		t.Fatal(err)
	}
	for _, id := range []int{9, 4} {
		if _, err := env.db.ExecWrite(`
			INSERT INTO comments (id, item_id, author_id, content, created_at, updated_at)
			VALUES (?, ?, ?, ?, ?, ?)
		`, id, env.itemID, env.userID, fmt.Sprintf("human-%d", id), base, base); err != nil {
			t.Fatal(err)
		}
	}
	service := services.NewCommentService(env.db)
	pages, err := service.GetFeedByItemIDs([]int{env.itemID}, false, services.CommentFeedOptions{Limit: 10})
	if err != nil {
		t.Fatalf("GetFeedByItemIDs: %v", err)
	}
	got := pages[env.itemID].Comments
	if len(got) != 4 {
		t.Fatalf("comments = %+v, want 4 merged rows", got)
	}
	wantIDs := []int{9, 4, -2, -7}
	for i, want := range wantIDs {
		if got[i].ID != want {
			var ids []int
			for _, c := range got {
				ids = append(ids, c.ID)
			}
			t.Fatalf("merged tie order = %v, want %v", ids, wantIDs)
		}
	}
}
