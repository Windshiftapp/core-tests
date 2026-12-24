//go:build test

package repository

import (
	"errors"
	"testing"
	"time"

	"windshift/internal/database"
	"windshift/internal/testutils"
)

func TestSCMGitHubAppStateConsumeIsActionBoundAndSingleUse(t *testing.T) {
	tdb := testutils.CreateTestDB(t, true)
	defer tdb.Close()

	userID := testutils.InsertID(t, tdb.Database, `
		INSERT INTO users (email, username, first_name, last_name, is_active)
		VALUES ('setup@example.com', 'setup', 'Setup', 'Admin', true)`)
	providerID, err := NewSCMGitHubAppRepository(tdb.Database).CreateDraft(t.Context(), "github-app-test", "GitHub App")
	if err != nil {
		t.Fatal(err)
	}
	states := NewSCMGitHubAppStateRepository(tdb.Database)
	if err := states.Create(t.Context(), "hash", providerID, userID, "manifest", "setup", time.Now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if _, err := states.Consume(t.Context(), "hash", userID, "install"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("wrong action error = %v, want ErrNotFound", err)
	}
	if _, err := states.Consume(t.Context(), "hash", userID, "manifest"); err != nil {
		t.Fatalf("manifest consume: %v", err)
	}
	if _, err := states.Consume(t.Context(), "hash", userID, "manifest"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("replay error = %v, want ErrNotFound", err)
	}
}

func TestSCMGitHubAppInstallationCannotBeRebound(t *testing.T) {
	tdb := testutils.CreateTestDB(t, true)
	defer tdb.Close()

	repo := NewSCMGitHubAppRepository(tdb.Database)
	providerID, err := repo.CreateDraft(t.Context(), "github-app-test", "GitHub App")
	if err != nil {
		t.Fatal(err)
	}
	if err := repo.SetInstallation(t.Context(), providerID, "111", "acme", 42); err != nil {
		t.Fatalf("initial installation: %v", err)
	}
	if err := repo.SetInstallation(t.Context(), providerID, "111", "acme", 42); err != nil {
		t.Fatalf("idempotent retry: %v", err)
	}
	if err := repo.SetInstallation(t.Context(), providerID, "222", "other", 43); !errors.Is(err, ErrGitHubAppInstallationBound) {
		t.Fatalf("different installation error = %v, want ErrGitHubAppInstallationBound", err)
	}
}

func TestSCMWebhookRotationPersistsTheRegisteredKey(t *testing.T) {
	tdb := testutils.CreateTestDB(t, true)
	defer tdb.Close()

	providerID := testutils.InsertID(t, tdb.Database, `
		INSERT INTO scm_providers (slug, name, provider_type, auth_method, enabled)
		VALUES ('github-webhook-test', 'GitHub', 'github', 'github_app', true)`)
	workspaceID := testutils.InsertID(t, tdb.Database, `
		INSERT INTO workspaces (name, key, description)
		VALUES ('Webhook WS', 'WH', '')`)
	connectionID := testutils.InsertID(t, tdb.Database, `
		INSERT INTO workspace_scm_connections (workspace_id, scm_provider_id)
		VALUES (?, ?)`, workspaceID, providerID)
	repoID := testutils.InsertID(t, tdb.Database, `
		INSERT INTO workspace_repositories
			(workspace_scm_connection_id, repository_external_id, repository_name, repository_url, default_branch)
		VALUES (?, '42', 'acme/repo', 'https://github.com/acme/repo', 'main')`, connectionID)

	webhooks := NewSCMWebhookRepository(tdb.Database)
	key, err := webhooks.RotateConfig(t.Context(), repoID, "key-one", "secret-one", `[]`, "hook-one", true)
	if err != nil {
		t.Fatal(err)
	}
	if key != "key-one" {
		t.Fatalf("first key = %q", key)
	}
	key, err = webhooks.RotateConfig(t.Context(), repoID, "key-two", "secret-two", `[]`, "hook-two", true)
	if err != nil {
		t.Fatal(err)
	}
	if key != "key-two" {
		t.Fatalf("second key = %q", key)
	}
	config, err := webhooks.GetConfig(t.Context(), repoID)
	if err != nil {
		t.Fatal(err)
	}
	if config.WebhookKey != "key-two" || config.ExternalID != "hook-two" {
		t.Fatalf("config = key %q external %q", config.WebhookKey, config.ExternalID)
	}
	hasManaged, err := webhooks.HasManagedForProvider(t.Context(), providerID)
	if err != nil {
		t.Fatal(err)
	}
	if !hasManaged {
		t.Fatal("managed hook was not detected for the provider")
	}
	err = database.WithTx(tdb.Database, func(tx database.Tx) error {
		hasManaged, err := webhooks.HasManagedForWorkspaceTx(t.Context(), tx, workspaceID)
		if err != nil {
			return err
		}
		if !hasManaged {
			t.Fatal("managed hook was not detected for the workspace")
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := webhooks.RotateConfig(t.Context(), repoID, "key-three", "secret-three", `[]`, "hook-three", false); err != nil {
		t.Fatal(err)
	}
	config, err = webhooks.GetConfig(t.Context(), repoID)
	if err != nil {
		t.Fatal(err)
	}
	if config.WebhookKey != "key-two" {
		t.Fatalf("non-rotating update changed key to %q", config.WebhookKey)
	}
}
