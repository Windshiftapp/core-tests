//go:build test

package services

import (
	"errors"
	"strings"
	"testing"

	"windshift/internal/repository"
	"windshift/internal/testutils"
)

func TestBDDExampleLookupBounded(t *testing.T) {
	service := newBDDExecutionFixture(t)
	db := service.db
	reads := &testutils.TestManagementReads{Database: db}
	service = NewTestRunService(reads)
	measure := func() (int, int) {
		t.Helper()
		reads.Reads = nil
		ctx, err := service.requireExampleContext(1, 1301, 1101, 0)
		if err != nil {
			t.Fatal(err)
		}
		if ctx.result.RowValues["role"] != "admin" || len(ctx.spec.Steps) != 2 {
			t.Fatalf("context = %+v", ctx)
		}
		var count, bytes, queries int
		for _, read := range reads.Reads {
			if !strings.Contains(read.SQL, "FROM test_run_case_snapshots") && !strings.Contains(read.SQL, "FROM test_example_results") {
				continue
			}
			n, b := reads.Measure(t, read)
			count += n
			bytes += b
			queries++
			reads.Explain(t, read)
		}
		if queries != 2 {
			t.Fatalf("BDD lookup queries = %d, want 2", queries)
		}
		return count, bytes
	}
	beforeRows, beforeBytes := measure()
	// Repository-level growth fixture: many unrelated snapshots and examples.
	for i := 0; i < 80; i++ {
		caseID := testutils.InsertID(t, db, `INSERT INTO test_cases (workspace_id, title, format) VALUES (1, 'unrelated', 'bdd')`)
		if _, err := db.Exec(`INSERT INTO test_run_case_snapshots (run_id, test_case_id, title, gherkin, spec) VALUES (1301, ?, 'unrelated', ?, '{}')`, caseID, strings.Repeat("large source ", 500)); err != nil {
			t.Fatal(err)
		}
		for j := 0; j < 5; j++ {
			if _, err := db.Exec(`INSERT INTO test_example_results (run_id, test_case_id, example_index, row_values) VALUES (1301, ?, ?, ?)`, caseID, j, `{"payload":"`+strings.Repeat("x", 1024)+`"}`); err != nil {
				t.Fatal(err)
			}
		}
	}
	afterRows, afterBytes := measure()
	t.Logf("BDD lookup growth: rows %d -> %d; value bytes %d -> %d", beforeRows, afterRows, beforeBytes, afterBytes)
	if afterRows != 2 || afterRows != beforeRows || afterBytes != beforeBytes {
		t.Errorf("lookup grew: rows %d -> %d; bytes %d -> %d", beforeRows, afterRows, beforeBytes, afterBytes)
	}
	// A legacy corrupt row outside the requested example must not be decoded.
	if _, err := db.Exec(`INSERT INTO test_example_results (run_id, test_case_id, example_index, row_values) VALUES (1301, 1101, 99, 'not json')`); err != nil {
		t.Fatal(err)
	}
	notes := "target only"
	result, err := service.UpdateExampleResult(1, 1301, 1101, 0, TestExampleResultUpdateRequest{Notes: &notes})
	if err != nil {
		t.Fatalf("example patch decoded unrelated row: %v", err)
	}
	if result.Notes != notes || result.ActualResult != "earlier output" {
		t.Fatalf("patch = %+v", result)
	}
	if err := service.UpdateExampleStepResult(1, 1301, 1101, 0, 1, TestExampleStepResultUpdateRequest{Notes: &notes}); err != nil {
		t.Fatalf("step patch decoded unrelated row: %v", err)
	}
}

func TestBDDExampleLookupErrors(t *testing.T) {
	service := newBDDExecutionFixture(t)
	caseID := testutils.InsertID(t, service.db, `INSERT INTO test_cases (workspace_id, title) VALUES (1, 'non BDD')`)
	if _, err := service.db.Exec(`INSERT INTO test_results (run_id, test_case_id) VALUES (1301, ?)`, caseID); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name                              string
		workspace, run, testCase, example int
		message                           string
	}{
		{"missing run", 1, 999999, 1101, 0, ""},
		{"foreign workspace", 2, 1301, 1101, 0, ""},
		{"outside run", 1, 1301, 999999, 0, ""},
		{"non BDD", 1, 1301, caseID, 0, "test case is not a BDD case in this run"},
		{"missing example", 1, 1301, 1101, 99, "example index does not exist for this scenario outline"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := service.UpdateExampleResult(tc.workspace, tc.run, tc.testCase, tc.example, TestExampleResultUpdateRequest{})
			stepErr := service.UpdateExampleStepResult(tc.workspace, tc.run, tc.testCase, tc.example, 1, TestExampleStepResultUpdateRequest{})
			for _, got := range []error{err, stepErr} {
				if tc.message == "" {
					if !errors.Is(got, repository.ErrNotFound) {
						t.Fatalf("error = %v, want not found", got)
					}
					continue
				}
				var validation *TestManagementValidationError
				if !errors.As(got, &validation) || got.Error() != tc.message {
					t.Fatalf("error = %v, want validation %q", got, tc.message)
				}
			}
		})
	}
}

func TestBDDExampleLookupReportsTargetCorruption(t *testing.T) {
	service := newBDDExecutionFixture(t)
	if _, err := service.db.Exec(`UPDATE test_run_case_snapshots SET spec = 'broken' WHERE run_id = 1301 AND test_case_id = 1101`); err != nil {
		t.Fatal(err)
	}
	_, err := service.requireExampleContext(1, 1301, 1101, 0)
	if err == nil || !strings.HasPrefix(err.Error(), "run snapshot is unreadable: ") {
		t.Fatalf("snapshot error = %v", err)
	}
	if _, err := service.db.Exec(`UPDATE test_run_case_snapshots SET spec = '{}' WHERE run_id = 1301 AND test_case_id = 1101`); err != nil {
		t.Fatal(err)
	}
	if _, err := service.db.Exec(`UPDATE test_example_results SET row_values = 'broken' WHERE run_id = 1301 AND test_case_id = 1101`); err != nil {
		t.Fatal(err)
	}
	_, err = service.requireExampleContext(1, 1301, 1101, 0)
	if err == nil || !strings.HasPrefix(err.Error(), "failed to decode example row values: ") {
		t.Fatalf("example error = %v", err)
	}
}
