//go:build test

package repository_test

import (
	"fmt"
	"testing"

	"windshift/internal/repository"
	"windshift/internal/services"
	"windshift/internal/testutils"
)

func TestTestCaseListLoadsLabelsForAllRowsInOneQuery(t *testing.T) {
	tdb := testutils.CreateTestDB(t, true)
	t.Cleanup(func() { _ = tdb.Close() })
	db := &labelQueryCounter{Database: tdb.GetDatabase()}
	ws := testutils.InsertID(t, db, "INSERT INTO workspaces (name, key) VALUES (?, ?)", "List label batching", "LLB")
	labelIDs := make([]int, 3)
	for i := range labelIDs {
		labelIDs[i] = testutils.InsertID(t, db, "INSERT INTO test_labels (workspace_id, name, color) VALUES (?, ?, ?)", ws, fmt.Sprintf("label-%d", 2-i), "#123456")
	}
	svc := services.NewTestCaseService(db)
	for i := 0; i < 4; i++ {
		if _, err := svc.Create(ws, services.TestCaseCreateRequest{
			Title:    fmt.Sprintf("Case %d", i),
			LabelIDs: labelIDs[:i%3+1],
		}); err != nil {
			t.Fatalf("create case %d: %v", i, err)
		}
	}
	db.reads = 0
	cases, err := svc.List(services.TestCaseListParams{WorkspaceID: ws, Limit: 100})
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if db.reads != 1 {
		t.Fatalf("List label queries = %d, want 1 independent of row count", db.reads)
	}
	if len(cases) != 4 {
		t.Fatalf("cases = %d, want 4", len(cases))
	}
	for _, tc := range cases {
		want := len(tc.Labels)
		if want == 0 {
			continue
		}
		for i := 1; i < len(tc.Labels); i++ {
			if tc.Labels[i-1].Name > tc.Labels[i].Name {
				t.Fatalf("case %d labels not sorted by name: %+v", tc.ID, tc.Labels)
			}
		}
	}
}

func TestFindLabelsByTestCaseIDsChunksLargeSets(t *testing.T) {
	tdb := testutils.CreateTestDB(t, true)
	t.Cleanup(func() { _ = tdb.Close() })
	db := tdb.GetDatabase()
	ws := testutils.InsertID(t, db, "INSERT INTO workspaces (name, key) VALUES (?, ?)", "Chunk labels", "CHK")
	labelID := testutils.InsertID(t, db, "INSERT INTO test_labels (workspace_id, name, color) VALUES (?, ?, ?)", ws, "chunk-label", "#123456")
	const total = 505
	ids := make([]int, 0, total)
	for i := 0; i < total; i++ {
		id := testutils.InsertID(t, db, `
			INSERT INTO test_cases (workspace_id, title, sort_order)
			VALUES (?, ?, ?)
		`, ws, fmt.Sprintf("Chunk case %d", i), i)
		ids = append(ids, id)
		if i == 0 || i == total-1 {
			if _, err := db.ExecWrite("INSERT INTO test_case_labels (test_case_id, label_id) VALUES (?, ?)", id, labelID); err != nil {
				t.Fatalf("link label %d: %v", i, err)
			}
		}
	}
	labels, err := repository.NewTestCaseRepository(db).FindLabelsByTestCaseIDs(ids)
	if err != nil {
		t.Fatalf("FindLabelsByTestCaseIDs: %v", err)
	}
	if len(labels[ids[0]]) != 1 || len(labels[ids[total-1]]) != 1 {
		t.Fatalf("boundary labels missing: first=%+v last=%+v", labels[ids[0]], labels[ids[total-1]])
	}
}
