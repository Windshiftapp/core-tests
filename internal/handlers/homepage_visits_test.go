//go:build test

package handlers

import (
	"testing"
	"time"

	"windshift/internal/repository"
	"windshift/internal/services"
	"windshift/internal/testutils"
	"windshift/internal/testutils/factory"
)

func TestHomepageRecentWorkspacesPreserveVisibleVisitOrder(t *testing.T) {
	t.Parallel()
	tdb := testutils.CreateTestDB(t, true)
	defer tdb.Close()
	f := factory.NewTestFactory(tdb.GetDatabase())
	user, older, err := f.CreateUserAndWorkspace()
	if err != nil {
		t.Fatal(err)
	}
	newer, err := f.CreateWorkspace(factory.CreateWorkspaceOpts{CreatorID: user, Key: "LATEST"})
	if err != nil {
		t.Fatal(err)
	}
	hidden, err := f.CreateWorkspace(factory.CreateWorkspaceOpts{CreatorID: user, Key: "HIDDEN"})
	if err != nil {
		t.Fatal(err)
	}
	h := &HomepageHandler{workspaceRepo: repository.NewWorkspaceRepository(tdb.GetDatabase())}
	now := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	visits := []services.WorkspaceVisit{
		{WorkspaceID: hidden, VisitedAt: now},
		{WorkspaceID: newer, VisitedAt: now.Add(-time.Minute), VisitCount: 2},
		{WorkspaceID: older, VisitedAt: now.Add(-time.Hour), VisitCount: 9},
	}
	got, err := h.getWorkspaceActivitiesBatch(visits, []int{older, newer})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].WorkspaceID != newer || got[0].WorkspaceKey != "LATEST" ||
		got[0].VisitCount != 2 || got[0].LastVisited != "2026-01-02T03:03:05Z" ||
		got[1].WorkspaceID != older || got[1].VisitCount != 9 {
		t.Fatalf("expected newest visible workspace first with matching visit metadata, got %+v", got)
	}
}
