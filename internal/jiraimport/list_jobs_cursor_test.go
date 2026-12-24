//go:build test

package jiraimport

import (
	"fmt"
	"reflect"
	"testing"
	"time"

	"windshift/internal/blobstore"
	"windshift/internal/testutils"
)

// TestListJobsWithOneReadConnection proves ListJobs releases its job cursor
// before loading the per-job entity counts and imported workspaces, so a
// one-connection read pool cannot deadlock.
func TestListJobsWithOneReadConnection(t *testing.T) {
	tdb := testutils.CreateTestDBWithReadConns(t, true, 1)
	defer func() { _ = tdb.Close() }()
	insertConnection(t, tdb, "connection-list-jobs")
	insertJob(t, tdb, "job-list-jobs", "connection-list-jobs", "completed")

	service := New(tdb.Database, blobstore.Disabled())
	workspaceID := testutils.InsertID(t, tdb.Database, `INSERT INTO workspaces (name, key) VALUES ('Imported', 'IMP')`)
	if err := service.RecordMapping("job-list-jobs", "workspace", "project", "IMP", workspaceID, map[string]any{"was_created": true}); err != nil {
		t.Fatal(err)
	}
	if err := service.RecordMapping("job-list-jobs", "item", "item", "IMP-1", 123, nil); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() {
		jobs, err := service.ListJobs()
		if err == nil && len(jobs) != 1 {
			err = fmt.Errorf("ListJobs returned %d jobs, want 1", len(jobs))
		}
		if err == nil && (jobs[0].ID != "job-list-jobs" || jobs[0].ImportedWorkspaceCount != 1 || jobs[0].ImportedItemCount != 1 || !reflect.DeepEqual(jobs[0].ImportedWorkspaces, []ImportedWorkspace{{ID: workspaceID, Key: "IMP", Name: "Imported"}})) {
			err = fmt.Errorf("ListJobs associations = %+v", jobs[0])
		}
		done <- err
	}()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("ListJobs: %v", err)
		}
	case <-time.After(20 * time.Second):
		t.Fatal("ListJobs deadlocked with a one-connection read pool")
	}
}
