package services

import (
	"context"
	"fmt"
	"path/filepath"
	"testing"

	"windshift/internal/database"
	"windshift/internal/repository"
)

func TestMilestoneProgressCountsDoneItemsAsCompleted(t *testing.T) {
	db, err := database.NewSQLiteDB(filepath.Join(t.TempDir(), "milestone-progress.db"))
	if err != nil {
		t.Fatalf("NewSQLiteDB: %v", err)
	}
	defer func() { _ = db.Close() }()
	if err := db.Initialize(); err != nil {
		t.Fatalf("Initialize: %v", err)
	}

	workspaceID := mustExecInsertID(t, db, `INSERT INTO workspaces (name, key) VALUES ('Test', 'TST')`)
	doneID := mustQueryID(t, db, `SELECT id FROM statuses WHERE name = 'Done'`)
	milestoneID := mustExecInsertID(t, db, `INSERT INTO milestones (name, is_global, workspace_id) VALUES ('1.0.0', false, ?)`, workspaceID)
	if _, err := CreateItem(db, ItemCreationParams{
		WorkspaceID:  workspaceID,
		Title:        "Completed feature",
		StatusID:     &doneID,
		MilestoneIDs: []int{milestoneID},
	}); err != nil {
		t.Fatalf("create item: %v", err)
	}

	progress, err := NewPlanningService(db).GetMilestoneProgress(milestoneID, []int{workspaceID})
	if err != nil {
		t.Fatalf("GetMilestoneProgress: %v", err)
	}
	if progress.TotalItems != 1 || progress.CompletedItems != 1 || progress.PercentComplete != 100 {
		t.Fatalf("progress = %d/%d (%.0f%%), want 1/1 (100%%)", progress.CompletedItems, progress.TotalItems, progress.PercentComplete)
	}
	if len(progress.StatusBreakdown) != 1 || !progress.StatusBreakdown[0].IsCompleted {
		t.Fatalf("status breakdown = %#v, want one completed category", progress.StatusBreakdown)
	}
}

// WI-2117: the report read pages by keyset (no count, no OFFSET) and still
// returns every item in the documented order.
func TestListProgressItemsKeysetPaginationIsCompleteAndOrdered(t *testing.T) {
	db := createPlanningTestDB(t)
	defer db.Close()
	env := setupPlanningTestEnv(t, db)

	for i := 0; i < 5; i++ {
		if _, err := CreateItem(db, ItemCreationParams{
			WorkspaceID:  env.WorkspaceID,
			Title:        fmt.Sprintf("Progress item %d", i),
			MilestoneIDs: []int{env.MilestoneID},
		}); err != nil {
			t.Fatalf("create item %d: %v", i, err)
		}
	}

	repo := repository.NewItemRepository(db)
	filters := repository.ItemFilters{MilestoneID: &env.MilestoneID}
	var got []repository.ProgressItemRow
	afterNumber, afterID := 0, 0
	for {
		rows, more, err := repo.ListProgressItems(context.Background(), repository.ItemListParams{
			WorkspaceIDs: []int{env.WorkspaceID},
			Filters:      filters,
		}, afterNumber, afterID, 2)
		if err != nil {
			t.Fatalf("ListProgressItems: %v", err)
		}
		got = append(got, rows...)
		if !more {
			break
		}
		if len(rows) == 0 {
			t.Fatal("more=true with no rows")
		}
		last := rows[len(rows)-1]
		afterNumber, afterID = last.WorkspaceItemNumber, last.ID
	}
	if len(got) != 5 {
		t.Fatalf("paged rows = %d, want 5", len(got))
	}
	for i := 1; i < len(got); i++ {
		if got[i-1].WorkspaceItemNumber >= got[i].WorkspaceItemNumber {
			t.Fatalf("rows not ordered by item number: %d then %d", got[i-1].WorkspaceItemNumber, got[i].WorkspaceItemNumber)
		}
	}

	progress, err := NewPlanningService(db).buildProgressReport(filters, []int{env.WorkspaceID})
	if err != nil {
		t.Fatalf("buildProgressReport: %v", err)
	}
	if progress.TotalItems != 5 {
		t.Fatalf("TotalItems = %d, want 5", progress.TotalItems)
	}
}
