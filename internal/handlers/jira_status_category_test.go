package handlers

import (
	"context"
	"testing"

	"windshift/internal/blobstore"
	"windshift/internal/testutils"
)

// WI-1178: two Jira statuses sharing a name but not a category must not collapse
// into one Windshift status, and every alias Jira ID must keep a mapping row.
func TestEnsureStatusesKeepsDistinctCategoriesForSameName(t *testing.T) {
	tdb := testutils.CreateTestDB(t, true)
	defer func() { _ = tdb.Close() }()
	tdb.SeedTestData(t)
	insertJiraImportConnection(t, tdb.Database, "conn-status-category")
	insertJiraImportJob(t, tdb.Database, "job-status-category", "conn-status-category", "running", []string{"APP"})
	handler := NewJiraImportHandler(tdb.Database, "jira-status-category-secret", "", blobstore.Disabled())

	result, err := handler.ensureStatuses(context.Background(), "job-status-category", []StatusMapping{
		{JiraIDs: []string{"1"}, JiraName: "In Review", CategoryKey: "done", CreateNew: true},
		{JiraIDs: []string{"2"}, JiraName: "In Review", CategoryKey: "indeterminate", CreateNew: true},
	})
	if err != nil {
		t.Fatalf("ensureStatuses: %v", err)
	}
	if result["1"] == 0 || result["2"] == 0 {
		t.Fatalf("result = %#v, want both statuses mapped", result)
	}
	if result["1"] == result["2"] {
		t.Fatalf("both Jira statuses mapped to the same Windshift status %d", result["1"])
	}

	var firstCategory, secondCategory int
	if err := tdb.QueryRow(`SELECT category_id FROM statuses WHERE id = ?`, result["1"]).Scan(&firstCategory); err != nil {
		t.Fatalf("read first category: %v", err)
	}
	if err := tdb.QueryRow(`SELECT category_id FROM statuses WHERE id = ?`, result["2"]).Scan(&secondCategory); err != nil {
		t.Fatalf("read second category: %v", err)
	}
	if firstCategory != 3 || secondCategory != 2 {
		t.Fatalf("categories = %d/%d, want 3 (done) and 2 (indeterminate)", firstCategory, secondCategory)
	}

	var mappingCount int
	if err := tdb.QueryRow(`
		SELECT COUNT(*) FROM jira_import_id_mappings
		WHERE job_id = ? AND entity_type = 'status'
	`, "job-status-category").Scan(&mappingCount); err != nil {
		t.Fatalf("count status mappings: %v", err)
	}
	if mappingCount != 2 {
		t.Fatalf("status mapping rows = %d, want 2 (one per alias Jira ID)", mappingCount)
	}
}
