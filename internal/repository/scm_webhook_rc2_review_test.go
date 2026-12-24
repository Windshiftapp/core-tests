//go:build test

package repository

import (
	"errors"
	"testing"

	"windshift/internal/testutils"
)

func seedSCMWebhookReviewRepo(t *testing.T, tdb *testutils.TestDB) (providerID, workspaceID, repoID int) {
	t.Helper()
	providerID = testutils.InsertID(t, tdb.Database, `
		INSERT INTO scm_providers (slug, name, provider_type, auth_method, enabled)
		VALUES ('github-pending-review', 'GitHub', 'github', 'github_app', true)`)
	workspaceID = testutils.InsertID(t, tdb.Database, `
		INSERT INTO workspaces (name, key, description)
		VALUES ('Pending Cleanup WS', 'PCW', '')`)
	connectionID := testutils.InsertID(t, tdb.Database, `
		INSERT INTO workspace_scm_connections (workspace_id, scm_provider_id)
		VALUES (?, ?)`, workspaceID, providerID)
	repoID = testutils.InsertID(t, tdb.Database, `
		INSERT INTO workspace_repositories
			(workspace_scm_connection_id, repository_external_id, repository_name, repository_url, default_branch)
		VALUES (?, '42', 'acme/repo', 'https://github.com/acme/repo', 'main')`, connectionID)
	return providerID, workspaceID, repoID
}

func TestSCMWebhookPendingCleanupSurvivesUntilTheRemoteDeleteSucceeds(t *testing.T) {
	tdb := testutils.CreateTestDB(t, true)
	t.Cleanup(func() { _ = tdb.Close() })

	providerID, workspaceID, repoID := seedSCMWebhookReviewRepo(t, tdb)
	webhooks := NewSCMWebhookRepository(tdb.Database)

	if _, err := webhooks.RotateConfig(t.Context(), repoID, "key-one", "secret-one", `[]`, "hook-one", true); err != nil {
		t.Fatalf("initial config: %v", err)
	}
	if _, err := webhooks.RotateConfigWithPending(t.Context(), repoID, "key-two", "secret-two", `[]`, "hook-two", "hook-one", true); err != nil {
		t.Fatalf("replacement config: %v", err)
	}

	config, err := webhooks.GetConfig(t.Context(), repoID)
	if err != nil {
		t.Fatalf("get config: %v", err)
	}
	if config.ExternalID != "hook-two" || config.PendingExternalID != "hook-one" {
		t.Fatalf("config = external %q pending %q, want hook-two/hook-one", config.ExternalID, config.PendingExternalID)
	}

	// The pending ID keeps provider and workspace deletion blocked until the
	// outgoing hook is actually removed remotely.
	hasManaged, err := webhooks.HasManagedForProvider(t.Context(), providerID)
	if err != nil {
		t.Fatalf("has managed for provider: %v", err)
	}
	if !hasManaged {
		t.Fatal("pending remote hook was not treated as managed provider state")
	}
	var workspaceManaged bool
	if err := tdb.QueryRow(`
		SELECT EXISTS(
			SELECT 1 FROM scm_webhooks sw
			JOIN workspace_repositories wr ON wr.id = sw.workspace_repository_id
			JOIN workspace_scm_connections wsc ON wsc.id = wr.workspace_scm_connection_id
			WHERE wsc.workspace_id = ? AND COALESCE(sw.pending_external_id, '') <> ''
		)`, workspaceID).Scan(&workspaceManaged); err != nil {
		t.Fatalf("check workspace pending hook: %v", err)
	}
	if !workspaceManaged {
		t.Fatal("pending cleanup did not survive in the local row")
	}

	// A stale clear must not drop a newer pending ID.
	if err := webhooks.ClearPendingExternalID(t.Context(), repoID, "hook-zero"); err != nil {
		t.Fatalf("clear stale pending id: %v", err)
	}
	config, err = webhooks.GetConfig(t.Context(), repoID)
	if err != nil {
		t.Fatalf("get config after stale clear: %v", err)
	}
	if config.PendingExternalID != "hook-one" {
		t.Fatalf("stale clear removed pending id: %q", config.PendingExternalID)
	}

	if err := webhooks.ClearPendingExternalID(t.Context(), repoID, "hook-one"); err != nil {
		t.Fatalf("clear pending id: %v", err)
	}
	config, err = webhooks.GetConfig(t.Context(), repoID)
	if err != nil {
		t.Fatalf("get config after clear: %v", err)
	}
	if config.PendingExternalID != "" {
		t.Fatalf("pending id = %q after successful cleanup", config.PendingExternalID)
	}
}

func TestSCMGitHubAppSetInstallationBindingRefusesRebind(t *testing.T) {
	tdb := testutils.CreateTestDB(t, true)
	t.Cleanup(func() { _ = tdb.Close() })

	repo := NewSCMGitHubAppRepository(tdb.Database)
	providerID, err := repo.CreateDraft(t.Context(), "github-app-binding-review", "GitHub App")
	if err != nil {
		t.Fatalf("create draft: %v", err)
	}
	if err := repo.SetInstallationBinding(t.Context(), providerID, "111"); err != nil {
		t.Fatalf("first binding: %v", err)
	}
	if err := repo.SetInstallationBinding(t.Context(), providerID, "111"); err != nil {
		t.Fatalf("idempotent binding: %v", err)
	}
	if err := repo.SetInstallationBinding(t.Context(), providerID, "222"); !errors.Is(err, ErrGitHubAppInstallationBound) {
		t.Fatalf("rebind error = %v, want ErrGitHubAppInstallationBound", err)
	}
	if err := repo.SetInstallationBinding(t.Context(), providerID, ""); err != nil {
		t.Fatalf("empty binding must be a no-op: %v", err)
	}

	provider, err := repo.Get(t.Context(), providerID)
	if err != nil {
		t.Fatalf("get provider: %v", err)
	}
	if provider.InstallationID != "111" {
		t.Fatalf("installation id = %q after refused rebind", provider.InstallationID)
	}
}

func TestSCMWebhookPendingReplacementAlsoPersistsAppliedEvents(t *testing.T) {
	tdb := testutils.CreateTestDB(t, true)
	t.Cleanup(func() { _ = tdb.Close() })

	_, _, repoID := seedSCMWebhookReviewRepo(t, tdb)
	webhooks := NewSCMWebhookRepository(tdb.Database)

	baseEvents := `["push","pull_request","release"]`
	issueEvents := `["push","pull_request","release","issues","issue_comment"]`
	if _, err := webhooks.RotateConfig(t.Context(), repoID, "key-one", "secret-one", baseEvents, "hook-one", true); err != nil {
		t.Fatalf("initial config: %v", err)
	}
	if _, err := webhooks.RotateConfigWithPending(t.Context(), repoID, "key-two", "secret-two", issueEvents, "hook-two", "hook-one", true); err != nil {
		t.Fatalf("replacement config: %v", err)
	}
	config, err := webhooks.GetConfig(t.Context(), repoID)
	if err != nil {
		t.Fatalf("get config: %v", err)
	}
	if config.Events != issueEvents {
		t.Fatalf("events = %q, want the applied replacement set %q", config.Events, issueEvents)
	}
	if config.ExternalID != "hook-two" || config.PendingExternalID != "hook-one" {
		t.Fatalf("config = external %q pending %q", config.ExternalID, config.PendingExternalID)
	}
}
