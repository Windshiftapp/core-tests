//go:build test

package jiraimport

import (
	"testing"

	"windshift/internal/blobstore"
	"windshift/internal/testutils"
	"windshift/internal/testutils/factory"
)

// WI-1174: once the real item-to-item link exists, the placeholder external
// link recorded while the target was missing must be removed.
func TestRemoveExternalIssueLinkClearsPlaceholder(t *testing.T) {
	tdb := testutils.CreateTestDB(t, true)
	defer func() { _ = tdb.Close() }()
	data := tdb.SeedTestData(t)
	insertConnection(t, tdb, "connection-ext-link")
	insertJob(t, tdb, "job-ext-link", "connection-ext-link", "running")
	service := New(tdb.Database, blobstore.Disabled())

	f := factory.NewTestFactory(tdb.Database)
	itemID, err := f.CreateItem(factory.CreateItemOpts{
		WorkspaceID: data.WorkspaceID,
		Title:       "Source issue",
		StatusID:    &data.StatusID,
		CreatorID:   &data.UserID,
	})
	if err != nil {
		t.Fatalf("create item: %v", err)
	}

	if err := service.UpsertExternalIssueLink("job-ext-link", itemID, "APP-1", "OPS-2", "Blocks", "outward", nil); err != nil {
		t.Fatalf("UpsertExternalIssueLink: %v", err)
	}
	assertExternalLinkCounts(t, tdb, itemID, 1, 1)

	if err := service.RemoveExternalIssueLink("job-ext-link", "APP-1", "OPS-2", "Blocks", "outward"); err != nil {
		t.Fatalf("RemoveExternalIssueLink: %v", err)
	}
	assertExternalLinkCounts(t, tdb, itemID, 0, 0)

	// Removing a link that was never recorded is a no-op.
	if err := service.RemoveExternalIssueLink("job-ext-link", "APP-1", "OPS-9", "Blocks", "outward"); err != nil {
		t.Fatalf("RemoveExternalIssueLink (missing): %v", err)
	}
}

func assertExternalLinkCounts(t *testing.T, tdb *testutils.TestDB, itemID, wantLinks, wantMappings int) {
	t.Helper()
	var links, mappings int
	if err := tdb.QueryRow(`SELECT COUNT(*) FROM item_integration_links WHERE item_id = ?`, itemID).Scan(&links); err != nil {
		t.Fatalf("count external links: %v", err)
	}
	if err := tdb.QueryRow(`
		SELECT COUNT(*) FROM jira_import_id_mappings WHERE entity_type = 'external_issue_link'
	`).Scan(&mappings); err != nil {
		t.Fatalf("count external link mappings: %v", err)
	}
	if links != wantLinks || mappings != wantMappings {
		t.Fatalf("links/mappings = %d/%d, want %d/%d", links, mappings, wantLinks, wantMappings)
	}
}
