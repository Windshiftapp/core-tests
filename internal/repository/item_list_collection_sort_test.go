package repository

import (
	"context"
	"testing"
	"time"

	"windshift/internal/database"
	"windshift/internal/itemorder"
	"windshift/internal/testutils"
)

// priorityIDByName returns the seeded priority ID and pins its urgency order so
// the test does not depend on the instance's default catalog ordering.
func priorityIDByName(t *testing.T, db database.Database, name string, sortOrder int) int {
	t.Helper()
	if _, err := db.ExecWrite(`UPDATE priorities SET sort_order = ? WHERE name = ?`, sortOrder, name); err != nil {
		t.Fatalf("set %s priority order: %v", name, err)
	}
	var id int
	if err := db.QueryRow(`SELECT id FROM priorities WHERE name = ?`, name).Scan(&id); err != nil {
		t.Fatalf("load %s priority: %v", name, err)
	}
	return id
}

// TestFindAllWithDetailsAppliesOrderedSortVector reproduces the WI-2371 release
// gate: priority urgency, then most-recent update, then Jira rank, with a stable
// item-ID tie-break. The sequence is read one row per page so a tie lands across
// a page boundary, and items without a priority sort last.
func TestFindAllWithDetailsAppliesOrderedSortVector(t *testing.T) {
	tdb := testutils.CreateTestDB(t, true)
	defer tdb.Close()
	db := tdb.GetDatabase()

	workspaceID := int(testutils.InsertID(t, db,
		`INSERT INTO workspaces (name, key, description, active) VALUES (?, ?, '', true)`,
		"Vector Sort", "VEC",
	))
	criticalID := priorityIDByName(t, db, "Critical", 1)
	lowID := priorityIDByName(t, db, "Low", 4)

	base := time.Date(2026, 1, 1, 9, 0, 0, 0, time.UTC)
	type seeded struct {
		title      string
		priorityID *int
		updatedAt  time.Time
		fracSeed   string
	}
	crit := func() *int { return &criticalID }
	low := func() *int { return &lowID }
	items := []seeded{
		// Critical group: newer update first; within the same timestamp the
		// canonical frac_index decides. The "b" and "a" rows tie on both
		// priority and timestamp and land on either side of a one-row page
		// boundary. rank stays NULL, so this only passes when the Rank term
		// reads the populated canonical ordering key.
		{title: "crit-b", priorityID: crit(), updatedAt: base.Add(2 * time.Hour), fracSeed: "b"},
		{title: "crit-a", priorityID: crit(), updatedAt: base.Add(2 * time.Hour), fracSeed: "a"},
		{title: "crit-old", priorityID: crit(), updatedAt: base.Add(1 * time.Hour), fracSeed: "a"},
		{title: "low", priorityID: low(), updatedAt: base.Add(3 * time.Hour), fracSeed: "a"},
		{title: "no-priority", priorityID: nil, updatedAt: base.Add(4 * time.Hour), fracSeed: "a"},
	}
	for number, item := range items {
		if _, err := db.ExecWrite(`
			INSERT INTO items (
				workspace_id, workspace_item_number, title, description,
				priority_id, frac_index, created_at, updated_at
			) VALUES (?, ?, ?, '', ?, ?, ?, ?)
		`,
			workspaceID, number+1, item.title, item.priorityID,
			item.fracSeed+string(rune('0'+number)),
			base.Format(time.RFC3339Nano), item.updatedAt.Format(time.RFC3339Nano),
		); err != nil {
			t.Fatalf("insert %q: %v", item.title, err)
		}
	}

	repo := NewItemRepository(db)
	sortTerms := itemorder.Sort{
		{Field: itemorder.FieldPriority, Direction: itemorder.Desc},
		{Field: itemorder.FieldUpdatedAt, Direction: itemorder.Desc},
		{Field: itemorder.FieldRank, Direction: itemorder.Asc},
	}

	var got []string
	for offset := 0; offset < len(items); offset++ {
		page, err := repo.FindAllWithDetailsPageContext(context.Background(), ItemListParams{
			WorkspaceIDs: []int{workspaceID},
			Pagination:   PaginationParams{Limit: 1, Offset: offset},
			SortTerms:    sortTerms,
		})
		if err != nil {
			t.Fatalf("list page at offset %d: %v", offset, err)
		}
		if page.Total != len(items) {
			t.Fatalf("total = %d, want %d", page.Total, len(items))
		}
		for _, item := range page.Items {
			got = append(got, item.Title)
		}
	}
	expectTitles(t, got, []string{"crit-a", "crit-b", "crit-old", "low", "no-priority"})
}

// TestFindAllWithDetailsPrioritySortUsesUrgencyNotID proves an ascending
// semantic sort puts the least urgent priority first while nulls still sort
// last, independent of the numeric priority IDs.
func TestFindAllWithDetailsPrioritySortUsesUrgencyNotID(t *testing.T) {
	tdb := testutils.CreateTestDB(t, true)
	defer tdb.Close()
	db := tdb.GetDatabase()

	workspaceID := int(testutils.InsertID(t, db,
		`INSERT INTO workspaces (name, key, description, active) VALUES (?, ?, '', true)`,
		"Urgency Sort", "URG",
	))
	lowID := priorityIDByName(t, db, "Low", 4)
	criticalID := priorityIDByName(t, db, "Critical", 1)
	base := time.Date(2026, 2, 1, 9, 0, 0, 0, time.UTC)
	for number, item := range []struct {
		title      string
		priorityID *int
	}{
		{title: "critical", priorityID: &criticalID},
		{title: "low", priorityID: &lowID},
		{title: "none", priorityID: nil},
	} {
		if _, err := db.ExecWrite(`
			INSERT INTO items (
				workspace_id, workspace_item_number, title, description,
				priority_id, frac_index, created_at, updated_at
			) VALUES (?, ?, ?, '', ?, ?, ?, ?)
		`,
			workspaceID, number+1, item.title, item.priorityID,
			"r"+string(rune('0'+number)), base.Format(time.RFC3339Nano), base.Format(time.RFC3339Nano),
		); err != nil {
			t.Fatalf("insert %q: %v", item.title, err)
		}
	}

	page, err := NewItemRepository(db).FindAllWithDetailsPageContext(context.Background(), ItemListParams{
		WorkspaceIDs: []int{workspaceID},
		Pagination:   PaginationParams{Limit: 10},
		SortBy:       "priority",
		SortAsc:      true,
	})
	if err != nil {
		t.Fatalf("list priority asc: %v", err)
	}
	titles := make([]string, len(page.Items))
	for i, item := range page.Items {
		titles[i] = item.Title
	}
	expectTitles(t, titles, []string{"low", "critical", "none"})
}

// TestFindAllWithDetailsNoDefaultKeepsNativeRank proves an empty sort vector
// keeps the native frac_index order, so existing collections are unchanged.
func TestFindAllWithDetailsNoDefaultKeepsNativeRank(t *testing.T) {
	tdb := testutils.CreateTestDB(t, true)
	defer tdb.Close()
	db := tdb.GetDatabase()

	workspaceID := int(testutils.InsertID(t, db,
		`INSERT INTO workspaces (name, key, description, active) VALUES (?, ?, '', true)`,
		"Native Sort", "NAT",
	))
	base := time.Date(2026, 3, 1, 9, 0, 0, 0, time.UTC)
	// Insertion order deliberately disagrees with frac_index order.
	for number, item := range []struct {
		title string
		frac  string
	}{
		{title: "second", frac: "b"},
		{title: "first", frac: "a"},
	} {
		if _, err := db.ExecWrite(`
			INSERT INTO items (
				workspace_id, workspace_item_number, title, description,
				frac_index, created_at, updated_at
			) VALUES (?, ?, ?, '', ?, ?, ?)
		`,
			workspaceID, number+1, item.title, item.frac,
			base.Format(time.RFC3339Nano), base.Format(time.RFC3339Nano),
		); err != nil {
			t.Fatalf("insert %q: %v", item.title, err)
		}
	}

	page, err := NewItemRepository(db).FindAllWithDetailsPageContext(context.Background(), ItemListParams{
		WorkspaceIDs: []int{workspaceID},
		Pagination:   PaginationParams{Limit: 10},
	})
	if err != nil {
		t.Fatalf("list native order: %v", err)
	}
	titles := make([]string, len(page.Items))
	for i, item := range page.Items {
		titles[i] = item.Title
	}
	expectTitles(t, titles, []string{"first", "second"})
}

// TestFindAllWithDetailsRankSortUsesCanonicalFracIndex proves the Rank term
// orders by the canonical manual rank the importer writes (frac_index), not the
// legacy lexorank column the importer leaves NULL. Descending must reverse the
// source sequence instead of returning item-ID order.
func TestFindAllWithDetailsRankSortUsesCanonicalFracIndex(t *testing.T) {
	tdb := testutils.CreateTestDB(t, true)
	defer tdb.Close()
	db := tdb.GetDatabase()

	workspaceID := int(testutils.InsertID(t, db,
		`INSERT INTO workspaces (name, key, description, active) VALUES (?, ?, '', true)`,
		"Rank Sort", "RNK",
	))
	base := time.Date(2026, 5, 1, 9, 0, 0, 0, time.UTC)
	// Insertion order is the reverse of the source rank sequence, so an item-ID
	// tie-break would produce the wrong order in both directions.
	for number, item := range []struct {
		title string
		frac  string
	}{
		{title: "third", frac: "c"},
		{title: "second", frac: "b"},
		{title: "first", frac: "a"},
	} {
		if _, err := db.ExecWrite(`
			INSERT INTO items (
				workspace_id, workspace_item_number, title, description,
				frac_index, rank, created_at, updated_at
			) VALUES (?, ?, ?, '', ?, NULL, ?, ?)
		`,
			workspaceID, number+1, item.title, item.frac,
			base.Format(time.RFC3339Nano), base.Format(time.RFC3339Nano),
		); err != nil {
			t.Fatalf("insert %q: %v", item.title, err)
		}
	}

	list := func(direction itemorder.Direction) []string {
		t.Helper()
		page, err := NewItemRepository(db).FindAllWithDetailsPageContext(context.Background(), ItemListParams{
			WorkspaceIDs: []int{workspaceID},
			Pagination:   PaginationParams{Limit: 10},
			SortTerms:    itemorder.Sort{{Field: itemorder.FieldRank, Direction: direction}},
		})
		if err != nil {
			t.Fatalf("list rank %s: %v", direction, err)
		}
		titles := make([]string, len(page.Items))
		for i, item := range page.Items {
			titles[i] = item.Title
		}
		return titles
	}

	expectTitles(t, list(itemorder.Asc), []string{"first", "second", "third"})
	expectTitles(t, list(itemorder.Desc), []string{"third", "second", "first"})
}

// TestFindAllWithDetailsPrioritySortOnUnfilteredWorkspace covers the workspace
// fast path, whose page query has no filter joins. Both directions must join
// priorities for page selection while the cached count stays join-free.
func TestFindAllWithDetailsPrioritySortOnUnfilteredWorkspace(t *testing.T) {
	tdb := testutils.CreateTestDB(t, true)
	defer tdb.Close()
	db := tdb.GetDatabase()

	workspaceID := int(testutils.InsertID(t, db,
		`INSERT INTO workspaces (name, key, description, active) VALUES (?, ?, '', true)`,
		"Fast Path Sort", "FPS",
	))
	lowID := priorityIDByName(t, db, "Low", 4)
	criticalID := priorityIDByName(t, db, "Critical", 1)
	base := time.Date(2026, 6, 1, 9, 0, 0, 0, time.UTC)
	for number, item := range []struct {
		title      string
		priorityID *int
	}{
		{title: "critical", priorityID: &criticalID},
		{title: "low", priorityID: &lowID},
	} {
		if _, err := db.ExecWrite(`
			INSERT INTO items (
				workspace_id, workspace_item_number, title, description,
				priority_id, frac_index, created_at, updated_at
			) VALUES (?, ?, ?, '', ?, ?, ?, ?)
		`,
			workspaceID, number+1, item.title, item.priorityID,
			"f"+string(rune('0'+number)),
			base.Format(time.RFC3339Nano), base.Format(time.RFC3339Nano),
		); err != nil {
			t.Fatalf("insert %q: %v", item.title, err)
		}
	}

	list := func(sortAsc bool) []string {
		t.Helper()
		ws := workspaceID
		page, err := NewItemRepository(db).FindAllWithDetailsPageContext(context.Background(), ItemListParams{
			WorkspaceIDs: []int{workspaceID},
			Filters:      ItemFilters{WorkspaceID: &ws},
			Pagination:   PaginationParams{Limit: 10},
			SortBy:       "priority",
			SortAsc:      sortAsc,
		})
		if err != nil {
			t.Fatalf("list priority asc=%t: %v", sortAsc, err)
		}
		titles := make([]string, len(page.Items))
		for i, item := range page.Items {
			titles[i] = item.Title
		}
		return titles
	}

	// Descending means most urgent first; ascending means least urgent first.
	expectTitles(t, list(false), []string{"critical", "low"})
	expectTitles(t, list(true), []string{"low", "critical"})
}
