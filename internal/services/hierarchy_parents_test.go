//go:build test

package services

import (
	"testing"

	"windshift/internal/database"
	"windshift/internal/testutils"
)

func insertHierarchyItem(t *testing.T, db database.Database, workspaceID int, number int, title string, parentID *int) int {
	t.Helper()
	id, err := CreateItem(db, ItemCreationParams{
		WorkspaceID: workspaceID, PinnedItemNumber: &number, Title: title, ParentID: parentID,
	})
	if err != nil {
		t.Fatalf("insert item %q: %v", title, err)
	}
	return int(id)
}

// TestResolveParentSummariesGatesCrossWorkspaceParents covers the shared parent
// disclosure gate: a parent in a workspace the caller cannot view is withheld,
// a same-workspace parent is always allowed, and the parent is revealed once
// its workspace becomes viewable.
func TestResolveParentSummariesGatesCrossWorkspaceParents(t *testing.T) {
	tdb := testutils.CreateTestDB(t, true)
	t.Cleanup(func() { tdb.Close() })
	data := tdb.SeedTestData(t)
	db := tdb.GetDatabase()

	config := DefaultPermissionCacheConfig()
	config.WarmupOnStartup = false
	permissions, err := NewPermissionService(db, config)
	if err != nil {
		t.Fatalf("create permission service: %v", err)
	}
	t.Cleanup(func() { _ = permissions.Close() })
	hierarchy := NewHierarchyService(db).WithPermissions(permissions)

	// A second workspace owned by another user with a Viewer role is restricted
	// to the seeded user until a role is granted there.
	otherUserID := testutils.InsertID(t, db, `
		INSERT INTO users (email, username, first_name, last_name, is_active)
		VALUES ('parent-gate-other@example.test', 'parent-gate-other', 'Other', 'User', true)
	`)
	restricted, err := NewWorkspaceService(db).Create(t.Context(), CreateWorkspaceParams{
		Name:      "Restricted Parent Workspace",
		Key:       "RPW",
		CreatorID: otherUserID,
	})
	if err != nil {
		t.Fatalf("create restricted workspace: %v", err)
	}
	restrictedID := restricted.Workspace.ID
	assignWorkspaceRoleByName(t, db, otherUserID, restrictedID, "Viewer")

	visibleWorkspaceID := data.WorkspaceID
	sameWorkspaceParentID := insertHierarchyItem(t, db, visibleWorkspaceID, 100, "Visible parent", nil)
	sameWorkspaceChildID := insertHierarchyItem(t, db, visibleWorkspaceID, 101, "Same-workspace child", &sameWorkspaceParentID)

	restrictedParentID := insertHierarchyItem(t, db, restrictedID, 7, "Restricted parent", nil)
	crossWorkspaceChildID := insertHierarchyItem(t, db, visibleWorkspaceID, 102, "Cross-workspace child", &restrictedParentID)

	refs := []ParentRef{
		{
			ChildID:                   sameWorkspaceChildID,
			ParentID:                  sameWorkspaceParentID,
			ChildWorkspaceID:          visibleWorkspaceID,
			ChildWorkspaceKey:         "TEST",
			ParentWorkspaceItemNumber: 100,
			ParentTitle:               "Visible parent",
		},
		{
			ChildID:                   crossWorkspaceChildID,
			ParentID:                  restrictedParentID,
			ChildWorkspaceID:          visibleWorkspaceID,
			ChildWorkspaceKey:         "TEST",
			ParentWorkspaceItemNumber: 7,
			ParentTitle:               "Restricted parent",
		},
	}

	summaries, err := hierarchy.ResolveParentSummaries(t.Context(), data.UserID, refs)
	if err != nil {
		t.Fatalf("ResolveParentSummaries: %v", err)
	}
	if summary, ok := summaries[sameWorkspaceChildID]; !ok || summary.Key != "TEST-100" || summary.Title != "Visible parent" {
		t.Fatalf("same-workspace parent = %+v ok=%v", summary, ok)
	}
	if summary, ok := summaries[crossWorkspaceChildID]; ok {
		t.Fatalf("restricted parent leaked: %+v", summary)
	}

	// Granting the caller a role on the restricted workspace makes the parent
	// viewable; the resolver must pick that up after cache invalidation.
	assignWorkspaceRoleByName(t, db, data.UserID, restrictedID, "Viewer")
	if err := permissions.InvalidateUserCache(data.UserID); err != nil {
		t.Fatalf("invalidate user cache: %v", err)
	}

	summaries, err = hierarchy.ResolveParentSummaries(t.Context(), data.UserID, refs)
	if err != nil {
		t.Fatalf("ResolveParentSummaries after grant: %v", err)
	}
	if summary, ok := summaries[crossWorkspaceChildID]; !ok || summary.Key != "RPW-7" || summary.Title != "Restricted parent" {
		t.Fatalf("now-visible parent = %+v ok=%v", summary, ok)
	}
}

// TestResolveParentSummariesFailsClosedWithoutPermissions ensures the resolver
// never discloses a parent when no permission checker was installed.
func TestResolveParentSummariesFailsClosedWithoutPermissions(t *testing.T) {
	tdb := testutils.CreateTestDB(t, true)
	t.Cleanup(func() { tdb.Close() })
	data := tdb.SeedTestData(t)
	db := tdb.GetDatabase()

	parentID := insertHierarchyItem(t, db, data.WorkspaceID, 200, "Parent", nil)
	childID := insertHierarchyItem(t, db, data.WorkspaceID, 201, "Child", &parentID)

	summaries, err := NewHierarchyService(db).ResolveParentSummaries(t.Context(), data.UserID, []ParentRef{{
		ChildID:                   childID,
		ParentID:                  parentID,
		ChildWorkspaceID:          data.WorkspaceID,
		ChildWorkspaceKey:         "TEST",
		ParentWorkspaceItemNumber: 200,
		ParentTitle:               "Parent",
	}})
	if err != nil {
		t.Fatalf("ResolveParentSummaries: %v", err)
	}
	if len(summaries) != 0 {
		t.Fatalf("resolver without permissions disclosed %+v", summaries)
	}
}
