//go:build test

package scm

import (
	"errors"
	"reflect"
	"testing"
	"time"

	"windshift/internal/models"
	"windshift/internal/testutils"
	"windshift/internal/validation"
)

func TestIssueSyncRepositoryBinding(t *testing.T) {
	t.Parallel()
	db := testutils.CreateTestDB(t, true)
	t.Cleanup(func() { _ = db.Close() })
	cfg := seedRepoCommentSyncConfig(t, db, "acme/widget", "https://forgejo.test")
	checkpoint := time.Date(2026, 8, 26, 12, 0, 0, 0, time.UTC)
	svc := NewIssueSyncService(db, nil)
	ctx := t.Context()
	issue := &Issue{ID: 1, Number: 1, Title: "Tracked issue", Body: "Original body", State: "open", URL: "https://forgejo.test/acme/widget/issues/1", UpdatedAt: checkpoint}
	if err := svc.createItemFromIssueWithBackfill(ctx, cfg, issue, false); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`UPDATE issue_sync_configs SET last_full_sync_at = ? WHERE id = ?`, checkpoint, cfg.ID); err != nil {
		t.Fatal(err)
	}
	alternate := testutils.InsertID(t, db, `INSERT INTO workspace_repositories
		(id, workspace_scm_connection_id, repository_external_id, repository_name, repository_url)
		VALUES (2, 1, 'ext-2', 'acme/other', 'https://forgejo.test/acme/other')`)
	load := func() (*models.IssueSyncConfig, []models.IssueSyncItem) {
		t.Helper()
		config, err := svc.GetSyncConfigForWorkspace(ctx, cfg.WorkspaceID)
		if err != nil || config == nil {
			t.Fatalf("load sync configuration: %+v, %v", config, err)
		}
		links, err := svc.GetSyncedItems(ctx, config, 25, 0)
		if err != nil {
			t.Fatal(err)
		}
		return config, links
	}
	before, links := load()
	if len(links) != 1 || before.LastFullSyncAt == nil || !before.LastFullSyncAt.Equal(checkpoint) || before.ReverseStatusMapping != cfg.ReverseStatusMapping {
		t.Fatalf("missing initial sync history: %+v, %+v", before, links)
	}
	_, err := svc.UpdateSyncConfig(ctx, before, models.IssueSyncConfigRequest{
		WorkspaceRepositoryID: alternate, DefaultItemTypeID: cfg.DefaultItemTypeID,
		ReverseStatusMapping: "{}", SyncEnabled: false,
	})
	var invalid *validation.ValidationError
	if !errors.As(err, &invalid) || invalid.Field != "workspace_repository_id" {
		t.Fatalf("expected repository validation error, got %v", err)
	}
	after, retained := load()
	if !reflect.DeepEqual(before, after) || !reflect.DeepEqual(links, retained) {
		t.Fatalf("rejected switch changed configuration or links: %+v, %+v", after, retained)
	}

	if err := svc.DeleteSyncConfig(ctx, before.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.CreateSyncConfig(ctx, cfg.WorkspaceID, 1, models.IssueSyncConfigRequest{WorkspaceRepositoryID: alternate}); err != nil {
		t.Fatal(err)
	}
	replacement, newLinks := load()
	if replacement.WorkspaceRepositoryID != alternate || replacement.LastFullSyncAt != nil || replacement.ReverseStatusMapping != "{}" || len(newLinks) != 0 {
		t.Fatalf("replacement inherited sync history: %+v, %+v", replacement, newLinks)
	}
	var title string
	if err := db.QueryRow(`SELECT title FROM items WHERE id = ?`, links[0].ItemID).Scan(&title); err != nil || title != issue.Title {
		t.Fatalf("original item after replacement: title=%q, err=%v", title, err)
	}
}
