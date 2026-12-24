//go:build test

package scm

import (
	"context"
	"database/sql"
	"errors"
	"testing"
	"time"

	"windshift/internal/database"
	"windshift/internal/models"
	"windshift/internal/testutils"
)

// newIssueSyncTargetedSchema opens the production schema so the targeted
// reconciliation and webhook-status paths run against the real tables and
// foreign keys.
func newIssueSyncTargetedSchema(t *testing.T) database.Database {
	t.Helper()
	tdb := testutils.CreateSQLiteTestDB(t, true)
	t.Cleanup(func() { _ = tdb.Close() })
	tdb.SeedTestData(t)
	return tdb.GetDatabase()
}

func seedIssueRepo(t *testing.T, db database.Database, workspaceID int, providerType string, externalID string) int {
	t.Helper()
	res, err := db.Exec("INSERT INTO scm_providers (provider_type, name, slug, auth_method) VALUES (?, ?, ?, 'pat')", providerType, providerType, providerType)
	if err != nil {
		t.Fatalf("seed provider: %v", err)
	}
	providerID, _ := res.LastInsertId()
	res, err = db.Exec("INSERT INTO workspace_scm_connections (workspace_id, scm_provider_id) VALUES (?, ?)", workspaceID, providerID)
	if err != nil {
		t.Fatalf("seed connection: %v", err)
	}
	connectionID, _ := res.LastInsertId()
	res, err = db.Exec(
		"INSERT INTO workspace_repositories (workspace_scm_connection_id, repository_external_id, repository_name, repository_url) VALUES (?, ?, ?, ?)",
		connectionID, externalID, "acme/widget", "https://example.com/acme/widget",
	)
	if err != nil {
		t.Fatalf("seed repository: %v", err)
	}
	repoID, _ := res.LastInsertId()
	return int(repoID)
}

func TestGetWebhookState_UnmanagedProviderIsPollingOnly(t *testing.T) {
	db := newIssueSyncTargetedSchema(t)
	repoID := seedIssueRepo(t, db, 1, "gitlab", "55")

	state, err := (&IssueSyncService{db: db}).GetWebhookState(context.Background(), repoID)
	if err != nil {
		t.Fatalf("GetWebhookState: %v", err)
	}
	if state.Managed {
		t.Fatal("gitlab must not report a managed hook")
	}
	if state.Configured {
		t.Fatal("gitlab must not report a configured managed hook")
	}
}

func TestGetWebhookState_ReportsConfiguredManagedHook(t *testing.T) {
	db := newIssueSyncTargetedSchema(t)
	repoID := seedIssueRepo(t, db, 1, "gitea", "77")
	if _, err := db.Exec(`
		INSERT INTO scm_webhooks (workspace_repository_id, webhook_key, webhook_external_id, webhook_secret_encrypted, events, is_active, last_delivery_at)
		VALUES (?, 'key', 'hook-1', '', '["push","issues"]', true, ?)
	`, repoID, time.Date(2026, 2, 3, 4, 5, 6, 0, time.UTC)); err != nil {
		t.Fatalf("seed webhook: %v", err)
	}

	state, err := (&IssueSyncService{db: db}).GetWebhookState(context.Background(), repoID)
	if err != nil {
		t.Fatalf("GetWebhookState: %v", err)
	}
	if !state.Managed || !state.Configured || !state.Active {
		t.Fatalf("unexpected state: %+v", state)
	}
	if state.LastDeliveryAt == nil {
		t.Fatal("last delivery timestamp missing")
	}
}

func TestRecordWebhookProvisioning_SurfacesFailureThenRecovery(t *testing.T) {
	db := newIssueSyncTargetedSchema(t)
	repoID := seedIssueRepo(t, db, 1, "github", "88")
	svc := &IssueSyncService{db: db}

	denied := errors.New("installation lacks repository_hooks write permission")
	if err := svc.RecordWebhookProvisioning(context.Background(), repoID, denied); err != nil {
		t.Fatalf("RecordWebhookProvisioning: %v", err)
	}
	state, err := svc.GetWebhookState(context.Background(), repoID)
	if err != nil {
		t.Fatalf("GetWebhookState: %v", err)
	}
	if !state.ProvisionFailed {
		t.Fatalf("provisioning failure not surfaced: %+v", state)
	}
	if state.ProvisionError == "" {
		t.Fatal("provisioning error text missing")
	}
	if state.LastFailureAt == nil || state.LastAttemptAt == nil {
		t.Fatal("provisioning timestamps missing")
	}

	if err := svc.RecordWebhookProvisioning(context.Background(), repoID, nil); err != nil {
		t.Fatalf("RecordWebhookProvisioning recovery: %v", err)
	}
	state, err = svc.GetWebhookState(context.Background(), repoID)
	if err != nil {
		t.Fatalf("GetWebhookState: %v", err)
	}
	if state.ProvisionFailed || state.ProvisionError != "" {
		t.Fatalf("provisioning failure not cleared: %+v", state)
	}
}

func TestLoadConfigForRepository_IgnoresDisabledSync(t *testing.T) {
	db := newIssueSyncTargetedSchema(t)
	repoID := seedIssueRepo(t, db, 1, "gitea", "99")

	svc := &IssueSyncService{db: db}
	if _, _, _, err := svc.loadConfigForRepository(context.Background(), repoID); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("err = %v, want sql.ErrNoRows when no config exists", err)
	}

	if _, err := db.Exec(`
		INSERT INTO issue_sync_configs (workspace_repository_id, sync_enabled, filter_labels)
		VALUES (?, false, '["bug"]')
	`, repoID); err != nil {
		t.Fatalf("seed config: %v", err)
	}
	if _, _, _, err := svc.loadConfigForRepository(context.Background(), repoID); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("err = %v, want sql.ErrNoRows for a disabled config", err)
	}

	if _, err := db.Exec("UPDATE issue_sync_configs SET sync_enabled = true WHERE workspace_repository_id = ?", repoID); err != nil {
		t.Fatalf("enable config: %v", err)
	}
	config, repoName, connectionID, err := svc.loadConfigForRepository(context.Background(), repoID)
	if err != nil {
		t.Fatalf("loadConfigForRepository: %v", err)
	}
	if config == nil || !config.SyncEnabled || repoName != "acme/widget" {
		t.Fatalf("unexpected config: %+v repo=%q", config, repoName)
	}
	if config.WorkspaceID != 1 {
		t.Fatalf("config.WorkspaceID = %d, want 1; a webhook before the first poll must create items in the workspace", config.WorkspaceID)
	}
	if connectionID <= 0 {
		t.Fatalf("connectionID = %d, want a resolved connection", connectionID)
	}
}

func TestSyncIssueByNumber_NoEnabledConfigIsANoOp(t *testing.T) {
	db := newIssueSyncTargetedSchema(t)
	repoID := seedIssueRepo(t, db, 1, "gitea", "99")
	svc := &IssueSyncService{db: db}

	// No provider credentials are seeded; a nil error proves the method returns
	// before resolving one.
	if err := svc.SyncIssueByNumber(context.Background(), repoID, 4); err != nil {
		t.Fatalf("SyncIssueByNumber = %v, want nil", err)
	}
}

func TestSinceCutoff_AppliesBoundedOverlap(t *testing.T) {
	if got := sinceCutoff(nil); got != nil {
		t.Fatalf("sinceCutoff(nil) = %v, want nil for a cold import", got)
	}
	checkpoint := time.Date(2026, 3, 4, 5, 6, 7, 0, time.UTC)
	got := sinceCutoff(&checkpoint)
	if got == nil {
		t.Fatal("sinceCutoff returned nil for a checkpoint")
	}
	want := checkpoint.Add(-issueSyncOverlap)
	if !got.Equal(want) {
		t.Fatalf("sinceCutoff = %v, want %v", got, want)
	}
	if !got.Before(checkpoint) {
		t.Fatal("overlap must start before the checkpoint")
	}
}

func TestIssueMatchesFilter(t *testing.T) {
	labeled := &Issue{Labels: []IssueLabel{{Name: "bug"}, {Name: "ui"}}}

	cases := []struct {
		name   string
		filter string
		issue  *Issue
		want   bool
	}{
		{"empty filter", "[]", &Issue{}, true},
		{"unset filter", "", labeled, true},
		{"matching label", `["bug"]`, labeled, true},
		{"every requested label", `["bug","ui"]`, labeled, true},
		{"partial match is excluded", `["bug","customer"]`, labeled, false},
		{"second label missing", `["docs","ui"]`, labeled, false},
		{"no matching label", `["docs"]`, labeled, false},
		{"unreadable filter fails open", "{", labeled, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			config := &models.IssueSyncConfig{FilterLabels: tc.filter}
			if got := issueMatchesFilter(config, tc.issue); got != tc.want {
				t.Fatalf("issueMatchesFilter = %v, want %v", got, tc.want)
			}
		})
	}
}
