//go:build test

package repository

import (
	"strings"
	"testing"

	"windshift/internal/testutils"
)

// TestBubbleModeSortUsesActivityIndex is the WI-2290 regression guard: the
// board's Bubble Mode orders by the null-safe recency expression, so the page
// selection must use the matching partial expression index instead of reading
// the workspace and sorting in a temporary B-tree.
func TestBubbleModeSortUsesActivityIndex(t *testing.T) {
	tdb := testutils.CreateTestDB(t, true)
	defer tdb.Close()
	db := tdb.GetDatabase()

	workspaceID := seedInterleavedWorkspaces(t, db, 4, 500)
	ws := workspaceID
	params := ItemListParams{
		WorkspaceIDs:     []int{workspaceID},
		Filters:          ItemFilters{WorkspaceID: &ws},
		SortBy:           "last_active_at",
		Pagination:       PaginationParams{Page: 1, Limit: 50},
		OmitDescriptions: true,
	}

	repo := NewItemRepository(db)
	where, args := repo.buildWhereClause(params)
	plan := repo.buildItemListPagePlan(params, ItemListFilterFromClause(), where, args)
	query := itemListPageIDQuery(plan, repo.buildOrderByClause(params), 50, 0)

	planText := capturePlanText(t, db, query, plan.pageArgs...)
	if !strings.Contains(planText, "idx_items_workspace_activity_active") {
		t.Fatalf("Bubble Mode page selection does not use the activity index:\n%s", planText)
	}
	if strings.Contains(strings.ToUpper(planText), "TEMP B-TREE") {
		t.Fatalf("Bubble Mode page selection still sorts in a temporary B-tree:\n%s", planText)
	}
}
