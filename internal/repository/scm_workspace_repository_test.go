//go:build test

package repository

import (
	"reflect"
	"testing"

	"windshift/internal/models"
	"windshift/internal/testutils"
)

// ListItemSCMLinkSummaries backs the Catch Me Up briefing's source-control
// section. It must read the columns item_scm_links actually has, keep links
// with a NULL title or state usable, and return only the requested item's
// links.
func TestListItemSCMLinkSummariesProjectsItemLinks(t *testing.T) {
	tdb := testutils.CreateTestDB(t, true)
	t.Cleanup(func() { _ = tdb.Close() })
	data := tdb.SeedTestData(t)
	db := tdb.GetDatabase()

	insert := func(label, query string, args ...any) int {
		t.Helper()
		return testutils.InsertID(t, db, query, args...)
	}

	itemID := insert("item", `
		INSERT INTO items (workspace_id, workspace_item_number, title, is_task, frac_index, created_at, updated_at)
		VALUES (?, 1, 'Fix importer', true, 'a0', CURRENT_TIMESTAMP, CURRENT_TIMESTAMP)
	`, data.WorkspaceID)
	otherItemID := insert("other item", `
		INSERT INTO items (workspace_id, workspace_item_number, title, is_task, frac_index, created_at, updated_at)
		VALUES (?, 2, 'Other', true, 'a1', CURRENT_TIMESTAMP, CURRENT_TIMESTAMP)
	`, data.WorkspaceID)
	providerID := insert("provider", `
		INSERT INTO scm_providers (slug, name, provider_type, auth_method, enabled)
		VALUES ('catch-me-up', 'Catch Me Up', 'gitea', 'pat', true)
	`)
	connectionID := insert("connection", `
		INSERT INTO workspace_scm_connections (workspace_id, scm_provider_id)
		VALUES (?, ?)
	`, data.WorkspaceID, providerID)
	repositoryID := insert("repository", `
		INSERT INTO workspace_repositories (workspace_scm_connection_id, repository_external_id, repository_name, repository_url)
		VALUES (?, '1', 'pienter/app', 'https://git.example/pienter/app')
	`, connectionID)

	link := func(item int, linkType, externalID string, title, state any) {
		t.Helper()
		insert("scm link", `
			INSERT INTO item_scm_links (item_id, workspace_repository_id, link_type, external_id, title, state)
			VALUES (?, ?, ?, ?, ?, ?)
		`, item, repositoryID, linkType, externalID, title, state)
	}
	link(itemID, "pull_request", "12", "CMU-1 Fix importer", "open")
	link(itemID, "pull_request", "13", nil, nil)
	link(itemID, "branch", "feature/CMU-1-fix-importer", nil, nil)
	link(itemID, "commit", "0123456789abcdef0123456789abcdef01234567", "CMU-1 Parse empty rows", nil)
	link(otherItemID, "branch", "feature/CMU-2-other", nil, nil)

	got, err := NewSCMWorkspaceRepository(db).ListItemSCMLinkSummaries(itemID)
	if err != nil {
		t.Fatalf("ListItemSCMLinkSummaries: %v", err)
	}
	want := []ItemSCMLinkSummary{
		{LinkType: models.SCMLinkTypePullRequest, ExternalID: "12", Title: "CMU-1 Fix importer", State: "open"},
		{LinkType: models.SCMLinkTypePullRequest, ExternalID: "13"},
		{LinkType: models.SCMLinkTypeBranch, ExternalID: "feature/CMU-1-fix-importer"},
		{LinkType: models.SCMLinkTypeCommit, ExternalID: "0123456789abcdef0123456789abcdef01234567", Title: "CMU-1 Parse empty rows"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("summaries:\n got %+v\nwant %+v", got, want)
	}
}
