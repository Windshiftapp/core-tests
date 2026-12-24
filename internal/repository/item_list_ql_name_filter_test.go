//go:build test

package repository

import (
	"context"
	"fmt"
	"slices"
	"testing"

	"windshift/internal/cql"
	"windshift/internal/testutils"
)

func TestBacklogIterationVisibility(t *testing.T) {
	t.Parallel()
	tdb := testutils.CreateTestDB(t, true)
	t.Cleanup(func() { tdb.Close() })
	ws := testutils.InsertID(t, tdb.DB, `INSERT INTO workspaces (name, key, description, active)
		VALUES ('Iteration visibility', 'IVS', '', true)`)
	var open, done int
	for completed, id := range map[bool]*int{false: &open, true: &done} {
		if err := tdb.QueryRow(`SELECT s.id FROM statuses s JOIN status_categories c ON c.id = s.category_id
			WHERE c.is_completed = ? ORDER BY s.id LIMIT 1`, completed).Scan(id); err != nil {
			t.Fatal(err)
		}
	}
	statuses := []string{"", "planned", "active", "completed", "cancelled"}
	for index, status := range statuses {
		var iteration any
		if status != "" {
			iteration = testutils.InsertID(t, tdb.DB, `INSERT INTO iterations
				(name, description, start_date, end_date, status, is_global, workspace_id)
				VALUES (?, '', '2026-08-01', '2026-08-31', ?, false, ?)`, "Sprint "+status, status, ws)
		}
		for offset, id := range []int{open, done} {
			number := index*2 + offset + 1
			testutils.InsertID(t, tdb.DB, `INSERT INTO items
				(workspace_id, workspace_item_number, title, description, status_id, iteration_id, frac_index)
				VALUES (?, ?, 'Report', '', ?, ?, ?)`, ws, number, id, iteration, fmt.Sprintf("0|%02d", number))
		}
	}
	evaluator := cql.NewEvaluator(nil, nil, tdb.GetDriverName())
	repo := NewItemRepository(tdb.GetDatabase())
	const hidden = `iterationStatus IS NULL OR iterationStatus NOT IN ("completed", "cancelled")`
	for _, tc := range []struct {
		query string
		want  []int
	}{
		{hidden, []int{1, 2, 3, 4, 5, 6}},
		{hidden + ` OR statusCompleted = false`, []int{1, 2, 3, 4, 5, 6, 7, 9}},
		{`iteration_status IN ("completed", "cancelled")`, []int{7, 8, 9, 10}},
	} {
		t.Run(tc.query, func(t *testing.T) {
			where, args, err := evaluator.EvaluateToSQL(tc.query)
			if err != nil {
				t.Fatal(err)
			}
			items, total, err := repo.FindAllWithDetails(ItemListParams{
				WorkspaceIDs: []int{ws}, Filters: ItemFilters{QLQuery: where, QLArgs: args, SearchQuery: "Report"},
				Pagination: PaginationParams{Limit: 50},
			})
			if err != nil {
				t.Fatal(err)
			}
			var got []int
			for _, item := range items {
				got = append(got, item.WorkspaceItemNumber)
				if want := statuses[(item.WorkspaceItemNumber-1)/2]; item.IterationStatus != want {
					t.Errorf("iteration_status = %q, want %q", item.IterationStatus, want)
				}
				detail, err := repo.FindByIDWithDetails(item.ID)
				if err != nil {
					t.Fatal(err)
				}
				if detail.IterationStatus != item.IterationStatus {
					t.Errorf("item %d refresh changed iteration status from %q to %q", item.ID, item.IterationStatus, detail.IterationStatus)
				}
				wantStart := ""
				if item.IterationID != nil {
					wantStart = "2026-08-01"
				}
				if item.IterationStartDate != wantStart || detail.IterationStartDate != wantStart {
					t.Errorf("item %d iteration start: list %q, detail %q, want %q", item.ID, item.IterationStartDate, detail.IterationStartDate, wantStart)
				}
				if (item.CompletedAt != nil) != (item.WorkspaceItemNumber%2 == 0) {
					t.Errorf("unexpected completion timestamp for item %d: %v", item.WorkspaceItemNumber, item.CompletedAt)
				}
			}
			slices.Sort(got)
			if total != len(tc.want) || !slices.Equal(got, tc.want) {
				t.Errorf("total %d, got %v, want %v", total, got, tc.want)
			}
		})
	}
}

func TestFindAllWithDetailsCQLNameFiltersJoinReferencedTables(t *testing.T) {
	tdb := testutils.CreateTestDB(t, true)
	t.Cleanup(func() { tdb.Close() })

	workspaceID := testutils.InsertID(t, tdb.DB, `
		INSERT INTO workspaces (name, key, description, active)
		VALUES ('Name Filter Workspace', 'NFW', '', true)`)
	iterationID := testutils.InsertID(t, tdb.DB, `
		INSERT INTO iterations (name, description, start_date, end_date, status, is_global, workspace_id)
		VALUES ('Release Iteration', '', '2026-08-01', '2026-08-31', 'active', false, ?)`, workspaceID)
	projectID := testutils.InsertID(t, tdb.DB, `
		INSERT INTO time_projects (name, description, status)
		VALUES ('Delivery Project', '', 'Active')`)

	var priorityID int
	if err := tdb.QueryRow("SELECT id FROM priorities WHERE name = 'High'").Scan(&priorityID); err != nil {
		t.Fatalf("load High priority: %v", err)
	}
	matchingID := testutils.InsertID(t, tdb.DB, `
		INSERT INTO items (
			workspace_id, workspace_item_number, title, description, priority_id,
			iteration_id, project_id, frac_index
		) VALUES (?, 1, 'Matching item', '', ?, ?, ?, '0|a')`,
		workspaceID, priorityID, iterationID, projectID)
	testutils.InsertID(t, tdb.DB, `
		INSERT INTO items (workspace_id, workspace_item_number, title, description, frac_index)
		VALUES (?, 2, 'Unmatched item', '', '0|b')`, workspaceID)

	tests := []struct {
		name  string
		query string
	}{
		{name: "priority", query: `priority = "High"`},
		{name: "iteration", query: `iterationname = "Release Iteration"`},
		{name: "project", query: `projectname = "Delivery Project"`},
	}

	evaluator := cql.NewEvaluator(nil, nil, tdb.GetDriverName())
	repo := NewItemRepository(tdb.GetDatabase())
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			where, args, err := evaluator.EvaluateToSQL(tt.query)
			if err != nil {
				t.Fatalf("evaluate %q: %v", tt.query, err)
			}

			items, total, err := repo.FindAllWithDetailsContext(context.Background(), ItemListParams{
				WorkspaceIDs: []int{workspaceID},
				Filters:      ItemFilters{QLQuery: where, QLArgs: args},
				Pagination:   PaginationParams{Limit: 100},
			})
			if err != nil {
				t.Fatalf("list items with %q: %v", tt.query, err)
			}
			if total != 1 || len(items) != 1 || items[0].ID != matchingID {
				t.Fatalf("results = total %d items %#v, want only item %d", total, items, matchingID)
			}
		})
	}
}
