//go:build test

package jiraimport

import (
	"testing"

	"windshift/internal/blobstore"
	"windshift/internal/jira"
	"windshift/internal/testutils"
)

// WI-1181: an operator-created iteration reused by a Jira sprint must survive
// cleanup. The importer records reuse, and cleanup must honor it.
func TestDeleteImportedDataPreservesReusedIteration(t *testing.T) {
	tdb := testutils.CreateTestDB(t, true)
	defer func() { _ = tdb.Close() }()
	data := tdb.SeedTestData(t)
	insertConnection(t, tdb, "connection-iteration-cleanup")
	insertJob(t, tdb, "job-iteration-cleanup", "connection-iteration-cleanup", "completed")
	service := New(tdb.Database, blobstore.Disabled())

	typeID, err := service.EnsureIterationType("Sprint", "#3b82f6", "test")
	if err != nil {
		t.Fatalf("EnsureIterationType: %v", err)
	}
	sprint := jira.JiraSprint{
		ID:        1,
		Name:      "Sprint One",
		State:     "active",
		StartDate: "2026-01-01",
		EndDate:   "2026-01-14",
	}

	iterationID, created, ok := service.EnsureSprintIteration(data.WorkspaceID, typeID, sprint)
	if !ok || !created {
		t.Fatalf("first EnsureSprintIteration = (%d, %t, %t), want created", iterationID, created, ok)
	}
	reusedID, created, ok := service.EnsureSprintIteration(data.WorkspaceID, typeID, sprint)
	if !ok || created || reusedID != iterationID {
		t.Fatalf("second EnsureSprintIteration = (%d, %t, %t), want reuse of %d", reusedID, created, ok, iterationID)
	}

	if err := service.RecordMapping("job-iteration-cleanup", "iteration", "1", "Sprint One", iterationID, map[string]any{"action": "reuse_existing"}); err != nil {
		t.Fatalf("RecordMapping: %v", err)
	}

	deleted, err := service.DeleteImportedData("job-iteration-cleanup", 0)
	if err != nil {
		t.Fatalf("DeleteImportedData: %v", err)
	}
	if deleted["iteration"] != 0 {
		t.Fatalf("deleted = %#v, want the reused iteration preserved", deleted)
	}
	var exists bool
	if err := tdb.QueryRow(`SELECT EXISTS(SELECT 1 FROM iterations WHERE id = ?)`, iterationID).Scan(&exists); err != nil {
		t.Fatalf("read iteration: %v", err)
	}
	if !exists {
		t.Fatal("reused iteration was deleted")
	}
}
