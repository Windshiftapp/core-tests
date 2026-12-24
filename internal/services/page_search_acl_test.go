//go:build test

package services

import (
	"testing"

	"windshift/internal/testutils"
)

// TestPageApplicationService_SearchSkipsRestrictedMatchesBeforeLimit is the
// WI-2197 regression: restricted pages that sort before an accessible match
// must not consume the result window. Both the workspace search and the
// cross-workspace summaries surface must keep walking candidates until they
// have enough authorized results.
func TestPageApplicationService_SearchSkipsRestrictedMatchesBeforeLimit(t *testing.T) {
	tdb := testutils.CreateTestDB(t, true)
	t.Cleanup(func() { tdb.Close() })
	data := tdb.SeedTestData(t)

	perm, err := NewPermissionService(tdb.GetDatabase(), DefaultPermissionCacheConfig())
	if err != nil {
		t.Fatalf("permission service: %v", err)
	}
	pageService := NewPageService(tdb.GetDatabase())
	application := NewPageApplicationService(pageService, NewPagePermissionService(tdb.GetDatabase(), perm))

	var viewerID int
	if err := tdb.QueryRowWrite(`
		INSERT INTO users (username, email, first_name, last_name, password_hash, is_active)
		VALUES ('page_search_viewer', 'page_search_viewer@test.com', 'Page', 'Viewer', 'hash', true)
		RETURNING id
	`).Scan(&viewerID); err != nil {
		t.Fatalf("create viewer: %v", err)
	}
	var viewerRoleID int
	if err := tdb.QueryRow(`SELECT id FROM workspace_roles WHERE name = 'Viewer'`).Scan(&viewerRoleID); err != nil {
		t.Fatalf("load Viewer role: %v", err)
	}
	if _, err := tdb.Exec(`
		INSERT INTO user_workspace_roles (user_id, workspace_id, role_id, granted_at)
		VALUES (?, ?, ?, CURRENT_TIMESTAMP)
	`, viewerID, data.WorkspaceID, viewerRoleID); err != nil {
		t.Fatalf("assign Viewer role: %v", err)
	}

	create := func(title string) int {
		page, err := pageService.Create(data.UserID, CreatePageInput{
			WorkspaceID: data.WorkspaceID,
			Title:       title,
			Content:     "body",
		})
		if err != nil {
			t.Fatalf("create %q: %v", title, err)
		}
		return page.ID
	}
	// Titles sort so the restricted pages occupy the whole result window that
	// the pre-fix code requested.
	restrictedA := create("Page 01 restricted")
	restrictedB := create("Page 02 restricted")
	accessible := create("Page 03 accessible")
	for _, pageID := range []int{restrictedA, restrictedB} {
		if _, err := pageService.GrantPermission(data.UserID, pageID, "user", data.UserID, "view"); err != nil {
			t.Fatalf("restrict page %d: %v", pageID, err)
		}
	}

	results, err := application.Search(viewerID, data.WorkspaceID, "Page", 1)
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if len(results) != 1 || results[0].ID != accessible {
		t.Fatalf("Search results = %+v, want only the accessible page %d", results, accessible)
	}

	summaries, err := application.ListSummariesAcrossWorkspaces(viewerID, []int{data.WorkspaceID}, "Page", 1)
	if err != nil {
		t.Fatalf("ListSummariesAcrossWorkspaces: %v", err)
	}
	if len(summaries) != 1 || summaries[0].PageID != accessible {
		t.Fatalf("summaries = %+v, want only the accessible page %d", summaries, accessible)
	}
}
