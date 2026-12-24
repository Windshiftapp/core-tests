//go:build test

package repository

import (
	"context"
	"database/sql"
	"fmt"
	"regexp"
	"strings"
	"testing"
	"time"

	"windshift/internal/database"
	"windshift/internal/testutils"
)

// capturePlanText returns the engine's query plan for one statement. PostgreSQL
// sequential scans are disabled so a small fixture cannot hide a missing index.
func capturePlanText(t *testing.T, db database.Database, query string, args ...any) string {
	t.Helper()

	var plan strings.Builder
	if db.GetDriverName() == "postgres" {
		tx, err := db.Begin()
		if err != nil {
			t.Fatalf("begin explain transaction: %v", err)
		}
		defer func() { _ = tx.Rollback() }()
		if _, err := tx.Exec("SET LOCAL enable_seqscan = off"); err != nil {
			t.Fatalf("disable sequential scan: %v", err)
		}
		rows, err := tx.Query("EXPLAIN "+query, args...)
		if err != nil {
			t.Fatalf("explain query: %v", err)
		}
		return postgresPlanText(t, rows)
	}

	rows, err := db.Query("EXPLAIN QUERY PLAN "+query, args...)
	if err != nil {
		t.Fatalf("explain query: %v", err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var id, parent, unused int
		var detail string
		if err := rows.Scan(&id, &parent, &unused, &detail); err != nil {
			t.Fatalf("scan SQLite plan: %v", err)
		}
		plan.WriteString(detail + "\n")
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("iterate SQLite plan: %v", err)
	}
	return plan.String()
}

func postgresPlanText(t *testing.T, rows *sql.Rows) string {
	t.Helper()
	defer func() { _ = rows.Close() }()
	var plan strings.Builder
	for rows.Next() {
		var line string
		if err := rows.Scan(&line); err != nil {
			t.Fatal(err)
		}
		plan.WriteString(line + "\n")
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return plan.String()
}

// seedInterleavedWorkspaces creates several workspaces whose items share one
// global rank order. A plan that seeks the global frac_index and filters by
// workspace therefore reads every other workspace's entries, which is what the
// per-workspace partial index exists to avoid.
func seedInterleavedWorkspaces(t *testing.T, db database.Database, workspaceCount, perWorkspace int) int {
	t.Helper()
	workspaceIDs := make([]int, workspaceCount)
	for i := range workspaceIDs {
		workspaceIDs[i] = int(testutils.InsertID(t, db, `INSERT INTO workspaces (name, key, description, active) VALUES (?, ?, '', true)`, fmt.Sprintf("Plan %d", i), fmt.Sprintf("PLAN%d", i)))
	}

	tx, err := db.Begin()
	if err != nil {
		t.Fatalf("begin seed: %v", err)
	}
	now := time.Now().UTC()
	total := workspaceCount * perWorkspace
	for i := 0; i < total; i++ {
		workspaceID := workspaceIDs[i%workspaceCount]
		if _, err := tx.Exec(`
			INSERT INTO items (workspace_id, workspace_item_number, title, description, frac_index, created_at, updated_at)
			VALUES (?, ?, ?, '', ?, ?, ?)
		`, workspaceID, i/workspaceCount+1, fmt.Sprintf("plan-%d", i), fmt.Sprintf("0|a%06dz", i), now, now); err != nil {
			_ = tx.Rollback()
			t.Fatalf("seed item %d: %v", i, err)
		}
	}
	if _, err := tx.Exec(`UPDATE items SET merged_into_item_id = 1 WHERE workspace_id = ? AND workspace_item_number % 100 = 7 AND id <> 1`, workspaceIDs[0]); err != nil {
		_ = tx.Rollback()
		t.Fatalf("mark merged: %v", err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatalf("commit seed: %v", err)
	}
	if _, err := db.Exec(`ANALYZE`); err != nil {
		t.Fatalf("analyze: %v", err)
	}
	return workspaceIDs[0]
}

// TestActiveItemListQueriesUsePartialIndexes is the WI-2286 regression guard:
// the workspace list count and the ranked page selection must stay on the
// active (unmerged) partial indexes instead of scanning the items table.
func TestActiveItemListQueriesUsePartialIndexes(t *testing.T) {
	tdb := testutils.CreateTestDB(t, true)
	defer tdb.Close()
	db := tdb.GetDatabase()

	workspaceID := seedInterleavedWorkspaces(t, db, 10, 2000)
	ws := workspaceID
	params := ItemListParams{
		WorkspaceIDs:     []int{workspaceID},
		Filters:          ItemFilters{WorkspaceID: &ws},
		Pagination:       PaginationParams{Page: 1, Limit: 50},
		OmitDescriptions: true,
	}

	repo := NewItemRepository(db)
	where, args := repo.buildWhereClause(params)
	plan := repo.buildItemListPagePlan(params, ItemListFilterFromClause(), where, args)
	if plan.workspaceCountID != workspaceID {
		t.Fatalf("page plan workspace count id = %d, want %d", plan.workspaceCountID, workspaceID)
	}

	countPlan := capturePlanText(t, db, plan.countQuery, plan.countArgs...)
	if !strings.Contains(countPlan, "idx_items_workspace_id_active") &&
		!strings.Contains(countPlan, "idx_items_workspace_frac_index_active") {
		t.Fatalf("workspace count does not use an active-item partial index:\n%s", countPlan)
	}

	// Model a freshly vacuumed import: the ranked page must skip directly
	// through the index rather than visiting the heap for each skipped ID.
	want := "idx_items_workspace_frac_index_active"
	if db.GetDriverName() == "postgres" {
		if _, err := db.Exec("VACUUM (ANALYZE) items"); err != nil {
			t.Fatalf("vacuum items: %v", err)
		}
		want = "Index Only Scan using " + want
	}
	pageQuery := itemListPageIDQuery(plan, repo.defaultOrderBy(), 51, 1500)
	pagePlan := capturePlanText(t, db, pageQuery, plan.pageArgs...)
	if !strings.Contains(pagePlan, want) {
		t.Fatalf("ranked page selection does not use %s:\n%s", want, pagePlan)
	}
	if db.GetDriverName() == "postgres" {
		// Exercise the normal planner too. An index-only page CTE is of little
		// use if the outer query scans and enriches every item before joining it.
		query := itemListHydratedPageQuery(plan, repo.defaultOrderBy(), 50, 1500, true)
		rows, err := db.Query("EXPLAIN "+query, plan.pageArgs...)
		if err != nil {
			t.Fatal(err)
		}
		explain := postgresPlanText(t, rows)
		// PostgreSQL disambiguates repeated aliases across CTE scopes (i, i_1, ...).
		// Do not count the separate primary-key lookup for the parent alias p.
		if !regexp.MustCompile(`Index Scan using items_pkey on items i(?:_\d+)? `).MatchString(explain) {
			t.Fatalf("hydration does not look up page items by primary key:\n%s", explain)
		}
	}
}

// TestActiveItemListCountExcludesMergedItems pins the total and page contents
// the partial index has to serve: merged duplicates stay out of both.
func TestActiveItemListCountExcludesMergedItems(t *testing.T) {
	tdb := testutils.CreateTestDB(t, true)
	defer tdb.Close()
	db := tdb.GetDatabase()

	workspaceID := seedInterleavedWorkspaces(t, db, 1, 200)
	ws := workspaceID
	page, err := NewItemRepository(db).FindAllWithDetailsPageContext(context.Background(), ItemListParams{
		WorkspaceIDs:     []int{workspaceID},
		Filters:          ItemFilters{WorkspaceID: &ws},
		Pagination:       PaginationParams{Page: 1, Limit: 50},
		OmitDescriptions: true,
	})
	if err != nil {
		t.Fatalf("list items: %v", err)
	}
	if page.Total != 198 {
		t.Fatalf("total = %d, want 198", page.Total)
	}
	if len(page.Items) != 50 {
		t.Fatalf("page items = %d, want 50", len(page.Items))
	}
	for _, item := range page.Items {
		if item.WorkspaceItemNumber%100 == 7 {
			t.Fatalf("merged item %d appeared in the list", item.ID)
		}
	}
}
