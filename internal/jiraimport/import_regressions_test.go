//go:build test

package jiraimport

import (
	"database/sql"
	"fmt"
	"strings"
	"testing"
	"unicode/utf8"

	"windshift/internal/blobstore"
	"windshift/internal/services"
	"windshift/internal/testutils"
	"windshift/internal/testutils/factory"
)

// WI-1182: a key rename between jobs must be reflected in the stored mapping.
func TestRecordMappingUpdatesJiraKeyOnConflict(t *testing.T) {
	tdb := testutils.CreateTestDB(t, true)
	defer func() { _ = tdb.Close() }()
	insertConnection(t, tdb, "connection-key-rename")
	insertJob(t, tdb, "job-key-rename", "connection-key-rename", "running")
	service := New(tdb.Database, blobstore.Disabled())

	if err := service.RecordMapping("job-key-rename", "item", "10001", "OLD-1", 42, map[string]any{"action": "create"}); err != nil {
		t.Fatalf("first RecordMapping: %v", err)
	}
	if err := service.RecordMapping("job-key-rename", "item", "10001", "NEW-2", 42, map[string]any{"action": "update_existing"}); err != nil {
		t.Fatalf("second RecordMapping: %v", err)
	}

	var key string
	if err := tdb.QueryRow(`
		SELECT jira_key FROM jira_import_id_mappings
		WHERE job_id = ? AND entity_type = ? AND jira_id = ?
	`, "job-key-rename", "item", "10001").Scan(&key); err != nil {
		t.Fatalf("read mapping: %v", err)
	}
	if key != "NEW-2" {
		t.Fatalf("jira_key = %q, want NEW-2 after rename", key)
	}
}

// WI-1157: truncation must not split a multi-byte rune.
func TestUniqueImportedUsernameTruncatesOnRuneBoundaries(t *testing.T) {
	tdb := testutils.CreateTestDB(t, true)
	defer func() { _ = tdb.Close() }()
	service := New(tdb.Database, blobstore.Disabled())

	base := strings.Repeat("名", 40)
	username, err := service.UniqueImportedUsername(base)
	if err != nil {
		t.Fatalf("UniqueImportedUsername: %v", err)
	}
	if !utf8.ValidString(username) {
		t.Fatalf("username %q is not valid UTF-8", username)
	}
	if got := utf8.RuneCountInString(username); got != 32 {
		t.Fatalf("username rune count = %d, want 32", got)
	}
	if want := strings.Repeat("名", 32); username != want {
		t.Fatalf("username = %q, want %q", username, want)
	}
}

// WI-1151: an older overlapping import must not be hidden behind newer
// unrelated imports.
func TestPreviousImportsFindsOlderOverlapBeyondRecentJobs(t *testing.T) {
	tdb := testutils.CreateTestDB(t, true)
	defer func() { _ = tdb.Close() }()
	insertConnection(t, tdb, "connection-old-overlap")
	service := New(tdb.Database, blobstore.Disabled())

	if _, err := tdb.ExecWrite(`
		INSERT INTO jira_import_jobs (id, connection_id, status, scope, config_json, completed_at)
		VALUES ('job-overlap', 'connection-old-overlap', 'completed', 'work_items', '{"project_keys":["APP"]}', '2026-01-01 00:00:00')
	`); err != nil {
		t.Fatalf("insert overlapping job: %v", err)
	}
	for i := 0; i < 10; i++ {
		if _, err := tdb.ExecWrite(`
			INSERT INTO jira_import_jobs (id, connection_id, status, scope, config_json, completed_at)
			VALUES (?, 'connection-old-overlap', 'completed', 'work_items', ?, ?)
		`, fmt.Sprintf("job-newer-%d", i), fmt.Sprintf(`{"project_keys":["OTHER%d"]}`, i), fmt.Sprintf("2026-01-%02d 00:00:00", i+2)); err != nil {
			t.Fatalf("insert newer job %d: %v", i, err)
		}
	}

	previous, err := service.PreviousImports([]string{"APP"})
	if err != nil {
		t.Fatalf("PreviousImports: %v", err)
	}
	if len(previous) != 1 || previous[0].JobID != "job-overlap" {
		t.Fatalf("previous imports = %#v, want the older overlapping job", previous)
	}
}

// WI-1150: a re-import must not regenerate the item's ordering.
func TestUpdateImportedItemPreservesFracIndex(t *testing.T) {
	tdb := testutils.CreateTestDB(t, true)
	defer func() { _ = tdb.Close() }()
	data := tdb.SeedTestData(t)
	service := New(tdb.Database, blobstore.Disabled())

	f := factory.NewTestFactory(tdb.Database)
	itemID, err := f.CreateItem(factory.CreateItemOpts{
		WorkspaceID: data.WorkspaceID,
		Title:       "Imported first",
		StatusID:    &data.StatusID,
		CreatorID:   &data.UserID,
	})
	if err != nil {
		t.Fatalf("create first item: %v", err)
	}
	if _, err := f.CreateItem(factory.CreateItemOpts{
		WorkspaceID: data.WorkspaceID,
		Title:       "Imported second",
		StatusID:    &data.StatusID,
		CreatorID:   &data.UserID,
	}); err != nil {
		t.Fatalf("create second item: %v", err)
	}

	var before sql.NullString
	if err := tdb.QueryRow(`SELECT frac_index FROM items WHERE id = ?`, itemID).Scan(&before); err != nil {
		t.Fatalf("read frac_index: %v", err)
	}
	if !before.Valid || before.String == "" {
		t.Fatalf("seeded item has no frac_index")
	}

	if _, err := service.UpdateImportedItem(itemID, services.ItemCreationParams{
		WorkspaceID: data.WorkspaceID,
		Title:       "Imported first renamed",
	}); err != nil {
		t.Fatalf("UpdateImportedItem: %v", err)
	}

	var after sql.NullString
	if err := tdb.QueryRow(`SELECT frac_index FROM items WHERE id = ?`, itemID).Scan(&after); err != nil {
		t.Fatalf("read frac_index after update: %v", err)
	}
	if after != before {
		t.Fatalf("frac_index changed from %q to %q on re-import", before.String, after.String)
	}
}
