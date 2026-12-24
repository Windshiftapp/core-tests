//go:build test

package services

import (
	"errors"
	"testing"

	"windshift/internal/repository"
	"windshift/internal/testutils"
)

func TestItemCoverageBatchesCasesAndPreservesLimits(t *testing.T) {
	t.Parallel()
	tdb := testutils.CreateTestDB(t, true)
	t.Cleanup(func() { _ = tdb.Close() })
	data := tdb.SeedTestData(t)
	db := tdb.GetDatabase()

	parentID := createKeyNumberItem(t, db, data.WorkspaceID, "Coverage parent", nil)
	children := make([]int, 0, 101)
	for i := 0; i < 101; i++ {
		children = append(children, createKeyNumberItem(t, db, data.WorkspaceID, "Criterion", &parentID))
	}
	var testsLinkTypeID int
	if err := db.QueryRow(`SELECT id FROM link_types WHERE builtin_key = 'tests'`).Scan(&testsLinkTypeID); err != nil {
		t.Fatalf("load tests link type: %v", err)
	}
	caseIDs := make([]int, 0, 51)
	for i := 0; i < 51; i++ {
		var id int
		if err := db.QueryRowWrite(`
			INSERT INTO test_cases (workspace_id, title, status)
			VALUES (?, ?, 'active') RETURNING id
		`, data.WorkspaceID, "Case").Scan(&id); err != nil {
			t.Fatalf("insert test case: %v", err)
		}
		caseIDs = append(caseIDs, id)
		if i%2 == 0 {
			if _, err := db.Exec(`
				INSERT INTO item_links (link_type_id, source_type, source_id, target_type, target_id)
				VALUES (?, 'item', ?, 'test_case', ?)
			`, testsLinkTypeID, parentID, id); err != nil {
				t.Fatalf("link parent to case: %v", err)
			}
			if _, err := db.Exec(`
				INSERT INTO item_links (link_type_id, source_type, source_id, target_type, target_id)
				VALUES (?, 'item', ?, 'test_case', ?)
			`, testsLinkTypeID, children[0], id); err != nil {
				t.Fatalf("link criterion to case: %v", err)
			}
		} else {
			if _, err := db.Exec(`
				INSERT INTO item_links (link_type_id, source_type, source_id, target_type, target_id)
				VALUES (?, 'test_case', ?, 'item', ?)
			`, testsLinkTypeID, id, parentID); err != nil {
				t.Fatalf("reverse link parent: %v", err)
			}
			if _, err := db.Exec(`
				INSERT INTO item_links (link_type_id, source_type, source_id, target_type, target_id)
				VALUES (?, 'test_case', ?, 'item', ?)
			`, testsLinkTypeID, id, children[0]); err != nil {
				t.Fatalf("reverse link criterion: %v", err)
			}
		}
	}
	// Both directions for the same pair must count once.
	if _, err := db.Exec(`
		INSERT INTO item_links (link_type_id, source_type, source_id, target_type, target_id)
		VALUES (?, 'test_case', ?, 'item', ?)
	`, testsLinkTypeID, caseIDs[0], children[0]); err != nil {
		t.Fatalf("duplicate reverse criterion link: %v", err)
	}
	// Inactive and foreign cases must be filtered before ranking.
	var inactiveID, foreignID int
	if err := db.QueryRowWrite(`INSERT INTO test_cases (workspace_id, title, status) VALUES (?, 'Inactive', 'inactive') RETURNING id`, data.WorkspaceID).Scan(&inactiveID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO workspaces (id, name, key, active) VALUES (2, 'Other', 'OTH', true)`); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRowWrite(`INSERT INTO test_cases (workspace_id, title, status) VALUES (2, 'Foreign', 'active') RETURNING id`).Scan(&foreignID); err != nil {
		t.Fatal(err)
	}
	for _, caseID := range []int{inactiveID, foreignID} {
		if _, err := db.Exec(`
			INSERT INTO item_links (link_type_id, source_type, source_id, target_type, target_id)
			VALUES (?, 'item', ?, 'test_case', ?)
		`, testsLinkTypeID, children[0], caseID); err != nil {
			t.Fatal(err)
		}
	}

	counting := testutils.CountQueries(db)
	permissions, err := NewPermissionService(counting, DefaultPermissionCacheConfig())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = permissions.Close() })
	app := NewTestManagementApplicationService(counting, permissions, nil)
	counting.ResetQueries()
	result, err := app.ItemCoverage(data.UserID, data.WorkspaceID, parentID)
	if err != nil {
		t.Fatalf("ItemCoverage: %v", err)
	}
	if got := counting.CountQueriesContaining("FROM item_links il"); got != 1 {
		t.Fatalf("ItemCoverage issued %d case-link queries, want 1", got)
	}
	if result.Basis != "direct_children" || !result.Truncated {
		t.Fatalf("basis=%q truncated=%v", result.Basis, result.Truncated)
	}
	if len(result.Criteria) != 100 || result.Covered != 1 || result.Uncovered != 99 {
		t.Fatalf("criteria=%d covered=%d uncovered=%d", len(result.Criteria), result.Covered, result.Uncovered)
	}
	if result.ItemTotalTestCases != 51 || len(result.ItemTestCases) != 50 {
		t.Fatalf("parent total=%d len=%d, want 51/50", result.ItemTotalTestCases, len(result.ItemTestCases))
	}
	if result.ItemTestCases[0].ID != caseIDs[0] || result.ItemTestCases[49].ID != caseIDs[49] {
		t.Fatalf("parent cases not ordered by id: first=%d last=%d", result.ItemTestCases[0].ID, result.ItemTestCases[49].ID)
	}
	first := result.Criteria[0]
	if first.ItemID != children[0] || !first.Covered || first.TotalTestCases != 51 || len(first.TestCases) != 50 {
		t.Fatalf("first criterion = %+v, want 51 total / 50 returned", first)
	}
	second := result.Criteria[1]
	if second.ItemID != children[1] || second.Covered || second.TotalTestCases != 0 || second.TestCases == nil || len(second.TestCases) != 0 {
		t.Fatalf("uncovered criterion = %+v", second)
	}

	// No children falls back to item basis and fills the parent once.
	leafID := createKeyNumberItem(t, db, data.WorkspaceID, "Leaf parent", nil)
	if _, err := db.Exec(`
		INSERT INTO item_links (link_type_id, source_type, source_id, target_type, target_id)
		VALUES (?, 'item', ?, 'test_case', ?)
	`, testsLinkTypeID, leafID, caseIDs[0]); err != nil {
		t.Fatal(err)
	}
	leaf, err := app.ItemCoverage(data.UserID, data.WorkspaceID, leafID)
	if err != nil {
		t.Fatalf("leaf coverage: %v", err)
	}
	if leaf.Basis != "item" || len(leaf.Criteria) != 1 || leaf.Criteria[0].ItemID != leafID ||
		leaf.ItemTotalTestCases != 1 || len(leaf.ItemTestCases) != 1 || leaf.Covered != 1 || leaf.Uncovered != 0 {
		t.Fatalf("leaf coverage = %+v", leaf)
	}

	var viewerID int
	if err := db.QueryRowWrite(`
		INSERT INTO users (email, username, first_name, last_name, password_hash, is_active)
		VALUES ('no-tests@example.test', 'no-tests', 'No', 'Tests', 'h', true) RETURNING id
	`).Scan(&viewerID); err != nil {
		t.Fatal(err)
	}
	assignWorkspaceRole(t, db, viewerID, data.WorkspaceID, "Viewer")
	if err := permissions.InvalidateUserCache(viewerID); err != nil {
		t.Fatal(err)
	}
	allowedTest, permErr := permissions.HasWorkspacePermission(viewerID, data.WorkspaceID, "test.view")
	if allowedTest || permErr != nil {
		t.Fatalf("viewer test.view allowed=%v err=%v", allowedTest, permErr)
	}
	if _, err := app.ItemCoverage(viewerID, data.WorkspaceID, parentID); !errors.Is(err, ErrTestManagementForbidden) {
		t.Fatalf("denied coverage error = %v, want forbidden", err)
	}
	if _, err := app.ItemCoverage(data.UserID, data.WorkspaceID, 999999); !errors.Is(err, repository.ErrNotFound) {
		t.Fatalf("missing coverage error = %v, want not found", err)
	}
}
