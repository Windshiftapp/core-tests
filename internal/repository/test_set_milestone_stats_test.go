//go:build test

package repository

import (
	"maps"
	"strings"
	"testing"

	"windshift/internal/models"
	"windshift/internal/testutils"
)

func TestMilestoneTestStatisticsScopeBeforeAggregation(t *testing.T) {
	t.Parallel()
	tdb := testutils.CreateTestDB(t, true)
	t.Cleanup(func() { _ = tdb.Close() })
	db := tdb.GetDatabase()
	exec := func(query string, args ...any) {
		t.Helper()
		if _, err := db.ExecWrite(query, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec(`INSERT INTO workspaces (id, name, key) VALUES (1, 'Visible', 'VIS'), (2, 'Hidden', 'HID')`)
	exec(`INSERT INTO milestones (id, name, is_global, workspace_id) VALUES
		(1, 'Global', true, NULL), (2, 'Local', false, 1), (3, 'Private', false, 2), (4, 'Empty', false, 1)`)
	exec(`INSERT INTO test_sets (id, workspace_id, milestone_id, name) VALUES
		(1, 1, 1, 'Plan'), (2, 1, 1, 'Another plan'), (3, 1, 2, 'Local plan'),
		(4, 2, 1, 'Hidden contribution'), (5, 2, 3, 'Hidden plan')`)
	exec(`INSERT INTO test_cases (id, workspace_id, title) VALUES (1, 1, 'First'), (2, 1, 'Second'), (3, 2, 'Hidden')`)
	exec(`INSERT INTO set_test_cases (set_id, test_case_id) VALUES (1,1), (1,2), (2,1), (4,3), (5,3)`)
	exec(`INSERT INTO test_runs (id, workspace_id, set_id, name, ended_at) VALUES
		(1, 1, 1, 'Success', CURRENT_TIMESTAMP), (2, 1, 1, 'Blocked', CURRENT_TIMESTAMP),
		(3, 1, 2, 'Running', NULL), (4, 1, 2, 'No results', CURRENT_TIMESTAMP),
		(5, 2, 4, 'Hidden', CURRENT_TIMESTAMP), (6, 2, 5, 'Private', CURRENT_TIMESTAMP)`)
	exec(`INSERT INTO test_results (run_id, test_case_id, status) VALUES
		(1,1,'passed'), (1,2,'skipped'), (2,1,'passed'), (2,2,'blocked'),
		(3,1,'failed'), (5,3,'passed'), (6,3,'failed')`)

	exec(`WITH RECURSIVE seq(n) AS (SELECT 1 UNION ALL SELECT n+1 FROM seq WHERE n < 512)
		INSERT INTO milestones (id, name, is_global, workspace_id)
		SELECT 100+n, 'Other ' || n, false, 1+n%2 FROM seq`)
	exec(`INSERT INTO test_sets (id, workspace_id, milestone_id, name)
		SELECT id, workspace_id, id, name FROM milestones WHERE id > 100`)
	exec(`WITH RECURSIVE seq(n) AS (SELECT 1 UNION ALL SELECT n+1 FROM seq WHERE n < 20)
		INSERT INTO test_cases (id, workspace_id, title)
		SELECT 100+n, 1+n%2, 'Case ' || n FROM seq`)
	exec(`INSERT INTO set_test_cases (set_id, test_case_id)
		SELECT s.id, c.id FROM test_sets s JOIN test_cases c ON c.workspace_id = s.workspace_id
		WHERE s.id > 100 AND c.id > 100`)
	exec(`WITH RECURSIVE seq(n) AS (SELECT 1 UNION ALL SELECT n+1 FROM seq WHERE n < 10)
		INSERT INTO test_runs (id, workspace_id, set_id, name, ended_at)
		SELECT s.id*10+n, s.workspace_id, s.id, 'Run ' || n, CURRENT_TIMESTAMP
		FROM test_sets s CROSS JOIN seq WHERE s.id > 100`)
	exec(`INSERT INTO test_results (run_id, test_case_id, status)
		SELECT r.id, c.test_case_id, 'passed' FROM test_runs r JOIN set_test_cases c ON c.set_id = r.set_id
		WHERE r.id > 100`)
	for _, table := range []string{"milestones", "test_sets", "test_runs", "set_test_cases", "test_results"} {
		exec("ANALYZE " + table)
	}

	reads := &testutils.TestManagementReads{Database: db}
	repo := NewTestSetRepository(reads)
	if got, err := repo.FindStatsByMilestoneIDs([]int{0, -1}, []int{1}); err != nil || len(got) != 0 || len(reads.Reads) != 0 {
		t.Fatalf("invalid milestone IDs: got %v, err %v, reads %d", got, err, len(reads.Reads))
	}
	check := func(scope []int, want map[int]models.MilestoneTestStats) {
		t.Helper()
		reads.Reads = nil
		got, err := repo.FindStatsByMilestoneIDs([]int{1, 2, 3, 4, 1, 0, -1}, scope)
		if err != nil {
			t.Fatal(err)
		}
		if !maps.Equal(got, want) {
			t.Fatalf("workspace scope %v: got %+v, want %+v", scope, got, want)
		}
		if len(reads.Reads) != 1 {
			t.Fatalf("workspace scope %v: got %d reads, want 1", scope, len(reads.Reads))
		}
	}
	check(nil, map[int]models.MilestoneTestStats{1: {}})
	check([]int{1, 2}, map[int]models.MilestoneTestStats{
		1: {TotalTestPlans: 3, TotalTestRuns: 5, SuccessfulTestRuns: 2, FailedTestRuns: 2, InProgressTestRuns: 1, TotalTestCases: 4},
		2: {TotalTestPlans: 1},
		3: {TotalTestPlans: 1, TotalTestRuns: 1, FailedTestRuns: 1, TotalTestCases: 1},
		4: {},
	})
	visible := map[int]models.MilestoneTestStats{
		1: {TotalTestPlans: 2, TotalTestRuns: 4, SuccessfulTestRuns: 1, FailedTestRuns: 2, InProgressTestRuns: 1, TotalTestCases: 3},
		2: {TotalTestPlans: 1},
		4: {},
	}
	check([]int{1}, visible)
	plan := reads.Explain(t, reads.Reads[0])
	checkMilestoneStatsLookups(t, db.GetDriverName(), plan)

	exec(`INSERT INTO test_runs (id, workspace_id, set_id, name, ended_at)
		VALUES (7, 2, 1, 'Foreign run linked to a visible plan', CURRENT_TIMESTAMP)`)
	exec(`INSERT INTO test_results (run_id, test_case_id, status) VALUES (7, 3, 'passed')`)
	check([]int{1}, visible)
}

func checkMilestoneStatsLookups(t *testing.T, driver, plan string) {
	t.Helper()
	if driver == "postgres" {
		if strings.Count(plan, "Index Cond: (set_id =") < 2 || !strings.Contains(plan, "Index Cond: (run_id =") {
			t.Error("expected indexed run and case lookups by set, and result lookups by run")
		}
		return
	}
	for table, key := range map[string]string{"test_runs": "set_id", "test_results": "run_id", "set_test_cases": "set_id"} {
		found := false
		for line := range strings.SplitSeq(plan, "\n") {
			if strings.Contains(line, "SEARCH ") && strings.Contains(line, table) && strings.Contains(line, "("+key+"=?") {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("expected %s lookup by %s", table, key)
		}
	}
}
