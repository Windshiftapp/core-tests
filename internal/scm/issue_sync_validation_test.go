//go:build test

package scm

import (
	"database/sql"
	"strings"
	"testing"

	"windshift/internal/models"
	"windshift/internal/testutils"
	"windshift/internal/testutils/factory"
)

func TestIssueSyncMissingStateRetainsStatusAndTracking(t *testing.T) {
	t.Parallel()
	db := testutils.CreateTestDB(t, true)
	t.Cleanup(func() { _ = db.Close() })
	data := db.SeedTestData(t)
	itemID, err := factory.NewTestFactory(db).CreateItem(factory.CreateItemOpts{
		WorkspaceID: data.WorkspaceID, CreatorID: &data.UserID, StatusID: &data.StatusID, Title: "Original",
	})
	if err != nil {
		t.Fatal(err)
	}
	tracking := createIssueSyncTracking(t, db, data.WorkspaceID, itemID)
	svc := NewIssueSyncService(db, nil)
	for _, mapping := range []string{`{}`, `[]`, `{"open":null}`, `{"closed":1}`} {
		cfg := &models.IssueSyncConfig{WorkspaceID: data.WorkspaceID, StatusMapping: mapping}
		err = svc.updateItemFromIssue(t.Context(), cfg, &Issue{State: "open", Title: "Changed"}, itemID, tracking)
		if err == nil || !strings.Contains(err.Error(), "status_mapping") {
			t.Errorf("mapping %s: expected status_mapping error, got %v", mapping, err)
		}
		var status sql.NullInt64
		var title string
		var synced sql.NullTime
		if err := db.QueryRow(`SELECT i.status_id, i.title, s.last_synced_at FROM items i JOIN issue_sync_items s ON s.item_id = i.id WHERE s.id = ?`, tracking).Scan(&status, &title, &synced); err != nil {
			t.Fatal(err)
		}
		if !status.Valid || int(status.Int64) != data.StatusID || title != "Original" || synced.Valid {
			t.Fatalf("mapping %s: status=%v title=%s last_synced_at=%v", mapping, status, title, synced)
		}
	}
}

func TestIssueSyncRejectsStaleWorkflowBeforeProviderOrCheckpoint(t *testing.T) {
	t.Parallel()
	db := testutils.CreateTestDB(t, true)
	t.Cleanup(func() { _ = db.Close() })
	cfg := seedRepoCommentSyncConfig(t, db, "owner/repo", "https://example.org")
	if _, err := db.Exec(`UPDATE issue_sync_configs SET status_mapping = '{"open":999999,"closed":999999}' WHERE id = ?`, cfg.ID); err != nil {
		t.Fatal(err)
	}
	svc := NewIssueSyncService(db, nil)
	for name, run := range map[string]func() error{
		"manual":    func() error { return svc.TriggerSync(t.Context(), cfg.ID) },
		"scheduled": func() error { return svc.SyncAll(t.Context()) },
		"webhook":   func() error { return svc.SyncIssueByNumber(t.Context(), cfg.WorkspaceRepositoryID, 1) },
	} {
		t.Run(name, func(t *testing.T) {
			err := run()
			if err == nil || !strings.Contains(err.Error(), "status_mapping") {
				t.Fatalf("want mapping error before provider resolution, got %v", err)
			}
			stored, err := svc.GetSyncConfigForWorkspace(t.Context(), cfg.WorkspaceID)
			if err != nil || stored == nil || !strings.Contains(stored.LastSyncError, "status_mapping") || stored.LastFullSyncAt != nil {
				t.Fatalf("unexpected sync state: %+v, %v", stored, err)
			}
		})
	}
}
