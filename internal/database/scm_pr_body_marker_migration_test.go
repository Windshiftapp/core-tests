//go:build test

package database_test

import (
	"testing"

	"windshift/internal/testutils"
)

// Existing installs stored the PR-body smart-commit marker only on item SCM
// links. The upgrade must copy every marked PR link into the PR-level table
// before a workspace move can delete those rows.
func TestSCMPRBodyMarkerMigrationBackfillsMarkedLinks(t *testing.T) {
	tdb := testutils.CreateTestDB(t, true)
	defer tdb.Close()
	db := tdb.GetDatabase()
	tdb.SeedTestData(t)

	providerID := testutils.InsertID(t, db,
		`INSERT INTO scm_providers (slug, name, provider_type, auth_method) VALUES ('migration-marker', 'Marker', 'github', 'pat')`)
	connectionID := testutils.InsertID(t, db,
		`INSERT INTO workspace_scm_connections (workspace_id, scm_provider_id) VALUES (1, ?)`, providerID)
	repositoryID := testutils.InsertID(t, db,
		`INSERT INTO workspace_repositories (workspace_scm_connection_id, repository_external_id, repository_name, repository_url)
		 VALUES (?, 'repo-1', 'org/repo', 'https://github.com/org/repo')`, connectionID)
	itemID := testutils.InsertID(t, db,
		`INSERT INTO items (workspace_id, workspace_item_number, title, frac_index) VALUES (1, 1, 'Marker item', ?)`, testutils.NextTestFracIndex())
	testutils.InsertID(t, db,
		`INSERT INTO item_scm_links (item_id, workspace_repository_id, link_type, external_id, smart_commits_applied_at)
		 VALUES (?, ?, 'pull_request', '42', CURRENT_TIMESTAMP)`, itemID, repositoryID)

	// Model an installation that predates the PR-level marker table.
	for _, statement := range []string{
		`DROP TABLE scm_pr_body_processing`,
		`DELETE FROM schema_migrations WHERE version = '20261215_scm_pr_body_processing'`,
	} {
		if _, err := tdb.ExecWrite(statement); err != nil {
			t.Fatalf("prepare pre-migration state: %v", err)
		}
	}
	if err := tdb.Initialize(); err != nil {
		t.Fatalf("run PR body marker migration: %v", err)
	}

	var markerCount int
	if err := tdb.QueryRow(`SELECT COUNT(*) FROM scm_pr_body_processing WHERE workspace_repository_id = ? AND pr_external_id = '42'`, repositoryID).Scan(&markerCount); err != nil || markerCount != 1 {
		t.Fatalf("backfilled markers = %d, %v; want 1", markerCount, err)
	}

	// Re-running initialization must not reset the marker.
	if err := tdb.Initialize(); err != nil {
		t.Fatalf("repeat initialize: %v", err)
	}
	if err := tdb.QueryRow(`SELECT COUNT(*) FROM scm_pr_body_processing WHERE workspace_repository_id = ? AND pr_external_id = '42'`, repositoryID).Scan(&markerCount); err != nil || markerCount != 1 {
		t.Fatalf("markers after repeat initialize = %d, %v; want 1", markerCount, err)
	}
}
