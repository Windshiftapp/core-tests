//go:build test

package handlers

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"windshift/internal/models"
	"windshift/internal/repository"
	"windshift/internal/services"
	"windshift/internal/testutils"
)

func TestGetCompletedItemsScopesHistoryBeforeFindingLatestCompletion(t *testing.T) {
	t.Parallel()
	tdb := testutils.CreateTestDB(t, true)
	t.Cleanup(func() { _ = tdb.Close() })
	db := tdb.GetDatabase()
	setup := newServiceSetup(t, tdb)
	viewer := setup.CreateUser("review@example.test", "reviewer", "Weekly", "Reviewer")
	other := setup.CreateUser("peer@example.test", "peer", "Review", "Peer")
	shared := setup.CreateWorkspace("Review", "REV")
	hidden := setup.CreateWorkspace("Private", "PRV")
	grantViewerRoleForAuthorizationTest(t, tdb, viewer, shared)
	grantViewerRoleForAuthorizationTest(t, tdb, other, hidden)

	first := time.Date(2026, 8, 25, 12, 0, 0, 0, time.UTC)
	last := first.AddDate(0, 0, 7)
	create := func(workspace, assignee int) int {
		t.Helper()
		done := 3
		id, err := services.CreateItem(db, services.ItemCreationParams{
			WorkspaceID: workspace, CreatorID: &other, AssigneeID: &assignee,
			Title: "Review task", Description: "Details", StatusID: &done,
			CreatedAt: &first, UpdatedAt: &first,
		})
		if err != nil {
			t.Fatal(err)
		}
		return int(id)
	}
	recompleted := create(shared, viewer)
	original := create(shared, viewer)
	closed, err := services.NewEnumService(db, services.NewStatusConfig()).Create(&models.Status{
		Name: "Closed", CategoryID: 3,
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	var history []repository.HistoryEntry
	change := func(itemID int, from, to string, at time.Time) {
		history = append(history, repository.HistoryEntry{
			ItemID: itemID, UserID: other, FieldName: "status_id",
			OldValue: from, NewValue: to, ChangedAt: at,
		})
	}
	change(recompleted, "3", "1", first.Add(time.Hour))
	change(recompleted, "1", "3", last)
	change(original, "3", strconv.Itoa(closed.GetID()), last.Add(time.Hour))
	for n := range 256 {
		workspace, assignee := shared, other
		if n%2 == 0 {
			workspace, assignee = hidden, viewer
		}
		id := create(workspace, assignee)
		for i := range 20 {
			at := first.Add(time.Duration(2*i+1) * time.Minute)
			change(id, "3", "1", at)
			change(id, "1", "3", at.Add(time.Minute))
		}
	}
	if err := repository.NewItemRepository(db).RecordHistoryBatch(db, history); err != nil {
		t.Fatal(err)
	}
	for _, query := range []string{"ANALYZE items", "ANALYZE item_history"} {
		if _, err := db.ExecWrite(query); err != nil {
			t.Fatal(err)
		}
	}
	reads := &testutils.TestManagementReads{Database: db}
	handler := NewReviewHandler(reads, newNegativeTestPermissionService(t, db))
	for _, tc := range []struct {
		start, end string
		want       []int
	}{
		{"2026-08-25", "2026-08-25", []int{original}},
		{"2026-09-01", "2026-09-01", []int{recompleted}},
		{"2026-08-25", "2026-09-01", []int{recompleted, original}},
	} {
		reads.Reads = nil
		req := httptest.NewRequest(http.MethodGet, "/api/reviews/completed-items?start_date="+tc.start+"&end_date="+tc.end, nil)
		rec := testutils.ExecuteRequest(t, handler.GetCompletedItems, testutils.WithAuthContext(req, testutils.TestUserWithID(viewer)))
		rec.AssertStatusCode(http.StatusOK)
		var items []models.Item
		if err := json.NewDecoder(rec.Body).Decode(&items); err != nil {
			t.Fatal(err)
		}
		if len(items) != len(tc.want) {
			t.Fatalf("%s through %s: got %d items, want %v", tc.start, tc.end, len(items), tc.want)
		}
		for i, id := range tc.want {
			at := first
			if id == recompleted {
				at = last
			}
			if items[i].ID != id || items[i].CompletedAt == nil || !items[i].CompletedAt.Equal(at) {
				t.Fatalf("item %d = %+v, want %d completed %v", i, items[i], id, at)
			}
		}
		if len(reads.Reads) != 1 {
			t.Fatalf("got %d review queries, want one", len(reads.Reads))
		}
	}
	plan := reads.Explain(t, reads.Reads[0])
	if db.GetDriverName() == "postgres" {
		if !strings.Contains(plan, "Index Cond: (item_id =") || strings.Contains(plan, "Seq Scan on item_history") {
			t.Fatal("expected item-scoped history lookup")
		}
		for line := range strings.SplitSeq(plan, "\n") {
			if strings.Contains(line, "on item_history ih") && !strings.Contains(line, "loops=2)") {
				t.Fatalf("expected history only for the two review items: %s", line)
			}
		}
	} else if !strings.Contains(plan, "SEARCH ih ") || !strings.Contains(plan, "(item_id=?)") || strings.Contains(plan, "SCAN ih") {
		t.Fatal("expected item-scoped history lookup")
	}
}
