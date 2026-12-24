//go:build test

package scm

import (
	"context"
	"testing"

	"windshift/internal/services"
	"windshift/internal/testutils"
)

// A workspace move deletes an item's SCM links. The merged PR body must still
// be treated as applied, otherwise a retried sync can replay #comment actions.
func TestPRBodyMarkerOutlivesItemLinks(t *testing.T) {
	tdb := testutils.CreateTestDB(t, true)
	if tdb.Engine == "sqlite" {
		t.Cleanup(func() { _ = tdb.Close() })
	}
	db := tdb.GetDatabase()
	tdb.SeedTestData(t)

	providerID := testutils.InsertID(t, db,
		`INSERT INTO scm_providers (slug, name, provider_type, auth_method) VALUES ('marker-test', 'Marker', 'github', 'pat')`)
	connectionID := testutils.InsertID(t, db,
		`INSERT INTO workspace_scm_connections (workspace_id, scm_provider_id) VALUES (1, ?)`, providerID)
	repositoryID := testutils.InsertID(t, db,
		`INSERT INTO workspace_repositories (workspace_scm_connection_id, repository_external_id, repository_name, repository_url)
		 VALUES (?, 'repo-1', 'org/repo', 'https://github.com/org/repo')`, connectionID)
	itemID, err := services.CreateItem(db, services.ItemCreationParams{WorkspaceID: 1, Title: "Marker item"})
	if err != nil {
		t.Fatalf("create marker item: %v", err)
	}
	linkID := testutils.InsertID(t, db,
		`INSERT INTO item_scm_links (item_id, workspace_repository_id, link_type, external_id)
		 VALUES (?, ?, 'pull_request', '42')`, itemID, repositoryID)

	service := NewSyncService(db, nil)
	ctx := context.Background()
	if service.prBodyAlreadyApplied(ctx, repositoryID, 42) {
		t.Fatal("PR body reported as applied before marking")
	}
	service.markPRBodyApplied(ctx, repositoryID, 42)
	if !service.prBodyAlreadyApplied(ctx, repositoryID, 42) {
		t.Fatal("PR body marker was not persisted")
	}

	var linkMarker any
	if err := db.QueryRow(`SELECT smart_commits_applied_at FROM item_scm_links WHERE id = ?`, linkID).Scan(&linkMarker); err != nil || linkMarker == nil {
		t.Fatalf("link marker = %v, %v; want a timestamp", linkMarker, err)
	}

	if _, err := db.ExecWrite(`DELETE FROM item_scm_links WHERE item_id = ?`, itemID); err != nil {
		t.Fatalf("delete item SCM links: %v", err)
	}
	if !service.prBodyAlreadyApplied(ctx, repositoryID, 42) {
		t.Fatal("PR body would be processed again after item SCM links were deleted")
	}
}
