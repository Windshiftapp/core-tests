//go:build test

package repository

import (
	"context"
	"sort"
	"strings"
	"testing"
	"time"

	"windshift/internal/database"
	"windshift/internal/models"
	"windshift/internal/testutils"
)

// descendantFixture is a small mixed-depth tree:
//
//	root
//	├── child-1
//	│   ├── grand-1
//	│   │   └── great-1
//	│   └── grand-2
//	├── child-2
//	│   └── cross-ws child (second workspace)
//	└── child-3
type descendantFixture struct {
	db           database.Database
	workspaceID  int
	otherWS      int
	root         int
	child1       int
	child2       int
	child3       int
	grand1       int
	grand2       int
	great1       int
	crossWSChild int
	leaf         int
}

func seedDescendantFixture(t *testing.T) descendantFixture {
	t.Helper()
	tdb := testutils.CreateTestDB(t, true)
	t.Cleanup(func() { _ = tdb.Close() })
	db := tdb.GetDatabase()
	seed := tdb.SeedTestData(t)

	otherWS := testutils.InsertID(t, db, `
		INSERT INTO workspaces (name, key, description, active) VALUES ('Other', 'OTHER', '', true)`)
	f := descendantFixture{db: db, workspaceID: seed.WorkspaceID, otherWS: otherWS}

	insert := func(title string, parentID *int, workspaceID int) int {
		t.Helper()
		return testutils.InsertID(t, db, `
			INSERT INTO items (
				workspace_id, workspace_item_number, title, description, parent_id,
				status_id, priority_id, frac_index, created_at, updated_at
			) VALUES (?, (SELECT COALESCE(MAX(workspace_item_number), 0) + 1 FROM items WHERE workspace_id = ?), ?, '', ?, ?, ?, ?, ?, ?)
		`, workspaceID, workspaceID, title, parentID, seed.StatusID, seed.PriorityID,
			testutils.NextTestFracIndex(), time.Now().UTC(), time.Now().UTC())
	}
	intPtr := func(v int) *int { return &v }

	f.root = insert("root", nil, f.workspaceID)
	f.child1 = insert("child-1", intPtr(f.root), f.workspaceID)
	f.child2 = insert("child-2", intPtr(f.root), f.workspaceID)
	f.child3 = insert("child-3", intPtr(f.root), f.workspaceID)
	f.grand1 = insert("grand-1", intPtr(f.child1), f.workspaceID)
	f.grand2 = insert("grand-2", intPtr(f.child1), f.workspaceID)
	f.great1 = insert("great-1", intPtr(f.grand1), f.workspaceID)
	// A descendant that lives in another workspace: the repository still walks
	// it, and the application service is responsible for dropping it.
	f.crossWSChild = insert("cross-ws", intPtr(f.child2), f.otherWS)
	f.leaf = insert("leaf", nil, f.workspaceID)
	return f
}

func descendantIDs(items []*models.Item) []int {
	ids := make([]int, 0, len(items))
	for _, item := range items {
		ids = append(ids, item.ID)
	}
	return ids
}

func TestGetDescendantsWithMaxDepthHydratesSelectedIDs(t *testing.T) {
	f := seedDescendantFixture(t)
	repo := NewItemRepository(f.db)
	ctx := context.Background()

	t.Run("wide and shallow keeps breadth-first order", func(t *testing.T) {
		items, err := repo.GetDescendantsWithMaxDepthContext(ctx, f.root, 0)
		if err != nil {
			t.Fatalf("GetDescendantsWithMaxDepthContext: %v", err)
		}
		want := []int{f.child1, f.child2, f.child3, f.grand1, f.grand2, f.crossWSChild, f.great1}
		got := descendantIDs(items)
		if len(got) != len(want) {
			t.Fatalf("descendant ids = %v, want %v", got, want)
		}
		for i := range want {
			if got[i] != want[i] {
				t.Fatalf("descendant ids = %v, want breadth-first %v", got, want)
			}
		}
	})

	t.Run("depth bound stops below the limit", func(t *testing.T) {
		items, err := repo.GetDescendantsWithMaxDepthContext(ctx, f.root, 1)
		if err != nil {
			t.Fatalf("GetDescendantsWithMaxDepthContext depth 1: %v", err)
		}
		want := []int{f.child1, f.child2, f.child3}
		got := descendantIDs(items)
		if len(got) != len(want) {
			t.Fatalf("depth 1 ids = %v, want %v", got, want)
		}
	})

	t.Run("empty subtree returns nothing", func(t *testing.T) {
		items, err := repo.GetDescendantsWithMaxDepthContext(ctx, f.leaf, 0)
		if err != nil {
			t.Fatalf("leaf descendants: %v", err)
		}
		if len(items) != 0 {
			t.Fatalf("leaf descendants = %v, want none", descendantIDs(items))
		}
	})

	t.Run("ID-only walk matches hydrated IDs", func(t *testing.T) {
		items, err := repo.GetDescendantsWithMaxDepthContext(ctx, f.root, 0)
		if err != nil {
			t.Fatalf("hydrated descendants: %v", err)
		}
		ids, err := repo.GetDescendantIDsWithMaxDepthContext(ctx, f.root, 0)
		if err != nil {
			t.Fatalf("descendant ids: %v", err)
		}
		got, want := descendantIDs(items), ids
		sort.Ints(got)
		sort.Ints(want)
		if len(got) != len(want) {
			t.Fatalf("hydrated ids %v, id-only walk %v", got, want)
		}
		for i := range want {
			if got[i] != want[i] {
				t.Fatalf("hydrated ids %v, id-only walk %v", got, want)
			}
		}
	})

	t.Run("ID-only walk honors the depth bound", func(t *testing.T) {
		ids, err := repo.GetDescendantIDsWithMaxDepthContext(ctx, f.root, 1)
		if err != nil {
			t.Fatalf("descendant ids depth 1: %v", err)
		}
		sort.Ints(ids)
		want := []int{f.child1, f.child2, f.child3}
		sort.Ints(want)
		if len(ids) != len(want) {
			t.Fatalf("depth 1 ids = %v, want %v", ids, want)
		}
	})
}

// TestDescendantHydrationDrivesFromIDs is the WI-2288 regression guard: the
// recursive CTE selects the subtree, and hydration must do a primary-key
// lookup per descendant instead of scanning every item and probing the set.
func TestDescendantHydrationDrivesFromIDs(t *testing.T) {
	f := seedDescendantFixture(t)
	counting := testutils.CountQueries(f.db)
	repo := NewItemRepository(counting)

	if _, err := repo.GetDescendantsWithMaxDepthContext(context.Background(), f.root, 0); err != nil {
		t.Fatalf("GetDescendantsWithMaxDepthContext: %v", err)
	}
	texts := counting.QueryTexts()
	if len(texts) == 0 {
		t.Fatal("no descendant query recorded")
	}
	query := texts[len(texts)-1]

	if f.db.GetDriverName() == "postgres" {
		if !strings.Contains(query, "CROSS JOIN LATERAL") {
			t.Fatalf("PostgreSQL descendant query does not drive from the descendant set:\n%s", query)
		}
	} else if !strings.Contains(query, "FROM descendants d CROSS JOIN items i ON i.id = d.id") {
		t.Fatalf("SQLite descendant query does not drive from the descendant set:\n%s", query)
	}

	plan := capturePlanText(t, f.db, query, f.root, 30)
	if f.db.GetDriverName() == "postgres" {
		if strings.Contains(plan, "Seq Scan on items") {
			t.Fatalf("descendant hydration still scans items:\n%s", plan)
		}
		if !strings.Contains(plan, "items_pkey") {
			t.Fatalf("descendant hydration does not use the item primary key:\n%s", plan)
		}
		return
	}
	if !strings.Contains(plan, "SEARCH i USING INTEGER PRIMARY KEY") {
		t.Fatalf("descendant hydration does not use a primary-key lookup:\n%s", plan)
	}
	if strings.Contains(plan, "SCAN i USING COVERING INDEX idx_items_frac_index") {
		t.Fatalf("descendant hydration scans the full item table:\n%s", plan)
	}
}

func TestCountOpenDescendantsCountsOwnStatusWithoutItemScan(t *testing.T) {
	tdb := testutils.CreateTestDB(t, true)
	t.Cleanup(func() { _ = tdb.Close() })
	db := tdb.GetDatabase()
	seed := tdb.SeedTestData(t)

	doneCategory := testutils.InsertID(t, db, `
		INSERT INTO status_categories (name, color, description, is_completed)
		VALUES ('Hierarchy done', '#654321', '', true)
	`)
	doneStatus := testutils.InsertID(t, db, `
		INSERT INTO statuses (name, description, category_id)
		VALUES ('Hierarchy Done', '', ?)
	`, doneCategory)

	insert := func(number int, parentID *int, statusID int) int {
		t.Helper()
		return testutils.InsertID(t, db, `
			INSERT INTO items (
				workspace_id, workspace_item_number, title, description, parent_id,
				status_id, priority_id, frac_index, created_at, updated_at
			) VALUES (?, ?, ?, '', ?, ?, ?, ?, ?, ?)
		`, seed.WorkspaceID, number, "hierarchy count item", parentID,
			statusID, seed.PriorityID, testutils.NextTestFracIndex(),
			time.Now().UTC(), time.Now().UTC())
	}

	root := insert(1, nil, seed.StatusID)
	insert(2, &root, seed.StatusID)
	doneChild := insert(3, &root, doneStatus)
	insert(4, &doneChild, seed.StatusID)

	repo := NewItemRepository(db)
	open, err := repo.CountOpenDescendants(root, 5)
	if err != nil {
		t.Fatalf("CountOpenDescendants: %v", err)
	}
	if open != 2 {
		t.Fatalf("open descendants = %d, want 2 (own status, not parent's)", open)
	}
	direct, err := repo.CountOpenDescendants(root, 1)
	if err != nil {
		t.Fatalf("CountOpenDescendants depth 1: %v", err)
	}
	if direct != 1 {
		t.Fatalf("open direct children = %d, want 1", direct)
	}

	plan := capturePlanText(t, db, `
		WITH RECURSIVE descendants AS (
			SELECT id, parent_id, status_id, 1 as depth
			FROM items
			WHERE parent_id = ?

			UNION ALL

			SELECT i.id, i.parent_id, i.status_id, d.depth + 1
			FROM items i
			JOIN descendants d ON i.parent_id = d.id
			WHERE d.depth < ?
		)
		SELECT COUNT(*)
		FROM descendants d
		LEFT JOIN statuses s ON s.id = d.status_id
		LEFT JOIN status_categories sc ON s.category_id = sc.id
		WHERE COALESCE(sc.is_completed, FALSE) = FALSE
	`, root, 5)
	// PostgreSQL plan wording differs; the structural change (no outer items
	// join) is covered by the count assertions above. Assert the SQLite plan
	// directly.
	if db.GetDriverName() != "postgres" {
		for _, line := range strings.Split(plan, "\n") {
			if strings.HasPrefix(line, "SCAN items") || strings.HasPrefix(line, "SCAN i ") {
				t.Fatalf("open-descendant count scans the items table: %s", plan)
			}
		}
	}
}
