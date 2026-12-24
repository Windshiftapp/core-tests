//go:build test

package services

import (
	"reflect"
	"testing"

	"windshift/internal/testutils"
)

func TestIterationProgressBatchMatchesSinglesAndLoadsMetadataOnce(t *testing.T) {
	tdb := testutils.CreateTestDB(t, true)
	t.Cleanup(func() { _ = tdb.Close() })
	data := tdb.SeedTestData(t)
	base := tdb.GetDatabase()

	permissions, err := NewPermissionService(base, DefaultPermissionCacheConfig())
	if err != nil {
		t.Fatalf("create permission service: %v", err)
	}
	t.Cleanup(func() { _ = permissions.Close() })

	iter1 := testutils.InsertID(t, base, `
		INSERT INTO iterations (name, description, start_date, end_date, status, is_global)
		VALUES ('Batch iteration one', 'one', '2026-07-01', '2026-07-10', 'active', TRUE)
	`)
	iter2 := testutils.InsertID(t, base, `
		INSERT INTO iterations (name, description, start_date, end_date, status, is_global)
		VALUES ('Batch iteration two', 'two', '2026-07-11', '2026-07-20', 'active', TRUE)
	`)
	emptyIter := testutils.InsertID(t, base, `
		INSERT INTO iterations (name, description, start_date, end_date, status, is_global)
		VALUES ('Batch iteration empty', '', '2026-07-21', '2026-07-31', 'planned', TRUE)
	`)
	otherWorkspace := testutils.InsertID(t, base,
		`INSERT INTO workspaces (name, key, description, active, is_personal) VALUES ('Hidden batch', 'HBATCH', '', TRUE, FALSE)`)
	// An explicit Viewer assignment in the other workspace closes the Everyone
	// fallback so the test user has no access there.
	otherUser := testutils.InsertID(t, base,
		`INSERT INTO users (email, username, first_name, last_name) VALUES ('hidden-batch@example.com', 'hidden-batch', 'Hidden', 'Batch')`)
	var viewerRole int
	if err := base.QueryRow(`SELECT id FROM workspace_roles WHERE builtin_key = 'viewer'`).Scan(&viewerRole); err != nil {
		t.Fatalf("load viewer role: %v", err)
	}
	if _, err := base.ExecWrite(`
		INSERT INTO user_workspace_roles (user_id, workspace_id, role_id, granted_at)
		VALUES (?, ?, ?, CURRENT_TIMESTAMP)
	`, otherUser, otherWorkspace, viewerRole); err != nil {
		t.Fatalf("assign viewer role: %v", err)
	}
	hiddenIter := testutils.InsertID(t, base, `
		INSERT INTO iterations (name, description, start_date, end_date, status, is_global, workspace_id)
		VALUES ('Hidden batch iteration', '', '2026-07-01', '2026-07-31', 'active', FALSE, ?)
	`, otherWorkspace)

	createItem := func(workspaceID, iterationID int, title string) int {
		t.Helper()
		id, err := CreateItem(base, ItemCreationParams{
			WorkspaceID: workspaceID,
			Title:       title,
			StatusID:    &data.StatusID,
			IterationID: &iterationID,
		})
		if err != nil {
			t.Fatalf("create item %q: %v", title, err)
		}
		return int(id)
	}
	createItem(data.WorkspaceID, iter1, "Visible one")
	createItem(data.WorkspaceID, iter2, "Visible two A")
	createItem(data.WorkspaceID, iter2, "Visible two B")
	createItem(otherWorkspace, iter1, "Hidden one")
	createItem(otherWorkspace, hiddenIter, "Hidden local")

	app := NewPlanningApplicationService(NewPlanningService(base), permissions, nil, nil)
	want := make(map[int]*IterationProgressReport)
	for _, id := range []int{iter1, iter2, emptyIter} {
		report, err := app.GetIterationProgress(data.UserID, id)
		if err != nil {
			t.Fatalf("GetIterationProgress(%d): %v", id, err)
		}
		want[id] = report
	}

	counting := testutils.CountQueries(base)
	countingApp := NewPlanningApplicationService(NewPlanningService(counting), permissions, nil, nil)
	counting.ResetQueries()
	got, err := countingApp.GetIterationProgressBatch(data.UserID, []int{iter1, iter2, emptyIter, hiddenIter, 999999, iter1})
	if err != nil {
		t.Fatalf("GetIterationProgressBatch: %v", err)
	}
	if len(got) != 3 {
		t.Fatalf("batch reports = %d, want 3 (hidden, missing and duplicate omitted)", len(got))
	}
	if got[iter1].TotalItems != 1 || got[iter2].TotalItems != 2 || got[emptyIter].TotalItems != 0 {
		t.Fatalf("batch totals = %d/%d/%d, want 1/2/0",
			got[iter1].TotalItems, got[iter2].TotalItems, got[emptyIter].TotalItems)
	}
	for id, expected := range want {
		if !reflect.DeepEqual(got[id], expected) {
			t.Fatalf("batch report %d = %#v, want single report %#v", id, got[id], expected)
		}
	}
	if metadata := counting.CountQueriesContaining("FROM iterations i"); metadata != 1 {
		t.Fatalf("iteration metadata queries = %d, want 1\n%s", metadata, queryTexts(counting))
	}
	if itemPages := counting.CountQueriesContaining("WITH page_items"); itemPages != 1 {
		t.Fatalf("item progress pages = %d, want 1\n%s", itemPages, queryTexts(counting))
	}
}
