//go:build test

package database_test

import (
	"testing"

	"windshift/internal/testutils"
)

func TestPerformanceAuditIndexesExist(t *testing.T) {
	tdb := testutils.CreateTestDB(t, true)
	defer tdb.Close()
	db := tdb.GetDatabase()

	indexes := []string{
		"idx_approval_requests_item_created",
		"idx_time_worklogs_user_start",
		"idx_time_worklogs_project_start",
	}
	for _, name := range indexes {
		if !indexExists(t, db, name) {
			t.Fatalf("index %s is missing after schema init", name)
		}
	}
}
