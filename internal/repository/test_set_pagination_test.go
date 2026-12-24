//go:build test

package repository

import (
	"testing"

	"windshift/internal/testutils"
)

func TestTestSetPageEmptyStatsAndWorkspaceScope(t *testing.T) {
	tdb := testutils.CreateTestDB(t, true)
	t.Cleanup(func() { tdb.Close() })
	db := tdb.GetDatabase()
	workspace := testutils.InsertID(t, db, `INSERT INTO workspaces (name, key) VALUES ('Plans', 'PLANS')`)
	foreign := testutils.InsertID(t, db, `INSERT INTO workspaces (name, key) VALUES ('Other', 'OTHER')`)
	milestone := testutils.InsertID(t, db, `INSERT INTO milestones (workspace_id, name, is_global) VALUES (?, 'foreign milestone', false)`, foreign)
	plan := testutils.InsertID(t, db, `INSERT INTO test_sets (workspace_id, name, description, milestone_id) VALUES (?, 'Empty plan', 'Description', ?)`, workspace, milestone)
	testutils.InsertID(t, db, `INSERT INTO test_sets (workspace_id, name, description) VALUES (?, 'Foreign plan', '')`, foreign)
	repo := NewTestSetRepository(db)
	sets, total, err := repo.FindPageWithStats(workspace, 1, 0)
	if err != nil {
		t.Fatal(err)
	}
	if total != 1 || len(sets) != 1 {
		t.Fatalf("page = %+v, total %d", sets, total)
	}
	set := sets[0]
	if set.ID != plan || set.WorkspaceID != workspace || set.Name != "Empty plan" || set.Description != "Description" || set.MilestoneID == nil || *set.MilestoneID != milestone || set.MilestoneName != "" || set.TestCaseCount != 0 || set.TotalRuns != 0 || set.SuccessfulRuns != 0 || set.FailedRuns != 0 || set.LastRunStatus != "" || set.LastRunDate != nil || set.CreatedAt.IsZero() || set.UpdatedAt.IsZero() {
		t.Fatalf("empty plan = %+v", set)
	}
	for _, scope := range []int{workspace, 999999} {
		sets, total, err = repo.FindPageWithStats(scope, 1, 100)
		wantTotal := 0
		if scope == workspace {
			wantTotal = 1
		}
		if err != nil || sets == nil || len(sets) != 0 || total != wantTotal {
			t.Fatalf("empty page = %+v, total %d, err %v", sets, total, err)
		}
	}
	for _, bounds := range [][2]int{{0, 0}, {-1, 0}, {1, -1}} {
		if _, _, err := repo.FindPageWithStats(workspace, bounds[0], bounds[1]); err == nil {
			t.Fatalf("invalid bounds accepted: %v", bounds)
		}
	}
}
