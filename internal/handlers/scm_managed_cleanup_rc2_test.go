//go:build test

package handlers

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"windshift/internal/scm"
	"windshift/internal/sso"
	"windshift/internal/testutils"
)

func seedManagedForgejoRepository(t *testing.T, tdb *testutils.TestDB, baseURL string, encryption *sso.SecretEncryption, externalID, pendingExternalID string) (handler *SCMItemLinksHandler, repoID int) {
	t.Helper()
	patEnc, err := encryption.Encrypt("pat")
	if err != nil {
		t.Fatalf("encrypt PAT: %v", err)
	}
	workspaceID := testutils.InsertID(t, tdb.Database, `
		INSERT INTO workspaces (name, key, description)
		VALUES ('Forgejo Cleanup WS', 'FCW', '')`)
	providerID := testutils.InsertID(t, tdb.Database, `
		INSERT INTO scm_providers (
			slug, name, provider_type, auth_method, enabled, base_url, personal_access_token_encrypted
		) VALUES ('forgejo-cleanup', 'Forgejo', 'gitea', 'pat', true, ?, ?)
	`, baseURL, patEnc)
	connectionID := testutils.InsertID(t, tdb.Database, `
		INSERT INTO workspace_scm_connections (workspace_id, scm_provider_id)
		VALUES (?, ?)`, workspaceID, providerID)
	repoID = testutils.InsertID(t, tdb.Database, `
		INSERT INTO workspace_repositories
			(workspace_scm_connection_id, repository_external_id, repository_name, repository_url, default_branch)
		VALUES (?, '7', 'acme/widget', ?, 'main')
	`, connectionID, baseURL+"/acme/widget")
	if _, err := tdb.Exec(`
		INSERT INTO scm_webhooks (
			workspace_repository_id, webhook_key, webhook_external_id,
			pending_external_id, webhook_secret_encrypted, events
		) VALUES (?, 'key-cleanup', ?, ?, 'encrypted', '[]')
	`, repoID, externalID, pendingExternalID); err != nil {
		t.Fatalf("seed webhook: %v", err)
	}
	handler = NewSCMItemLinksHandler(tdb.Database, encryption, nil, "https://windshift.test", nil)
	return handler, repoID
}

func TestRemoveManagedRepositoryWebhooksDeletesForgejoHooks(t *testing.T) {
	encryption := sso.NewSecretEncryption("test-session-secret")
	var deletions atomic.Int32
	mux := http.NewServeMux()
	mux.HandleFunc("/api/v1/repos/acme/widget/hooks/77", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodDelete {
			t.Errorf("method = %s, want DELETE", r.Method)
		}
		deletions.Add(1)
		w.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("/api/v1/repos/acme/widget/hooks/78", func(w http.ResponseWriter, r *http.Request) {
		deletions.Add(1)
		w.WriteHeader(http.StatusNoContent)
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	tdb := testutils.CreateTestDB(t, true)
	t.Cleanup(func() { _ = tdb.Close() })
	handler, repoID := seedManagedForgejoRepository(t, tdb, srv.URL, encryption, "77", "78")

	if err := removeManagedRepositoryWebhooks(context.Background(), handler.webhookRepo, handler.credResolver, repoID); err != nil {
		t.Fatalf("remove managed webhooks: %v", err)
	}
	if got := deletions.Load(); got != 2 {
		t.Fatalf("remote deletions = %d, want both the current and pending hook removed", got)
	}
}

func TestRemoveManagedRepositoryWebhooksTreatsForgejo404AsGone(t *testing.T) {
	encryption := sso.NewSecretEncryption("test-session-secret")
	mux := http.NewServeMux()
	mux.HandleFunc("/api/v1/repos/acme/widget/hooks/77", func(w http.ResponseWriter, _ *http.Request) {
		http.NotFound(w, nil)
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	tdb := testutils.CreateTestDB(t, true)
	t.Cleanup(func() { _ = tdb.Close() })
	handler, repoID := seedManagedForgejoRepository(t, tdb, srv.URL, encryption, "77", "")

	if err := removeManagedRepositoryWebhooks(context.Background(), handler.webhookRepo, handler.credResolver, repoID); err != nil {
		t.Fatalf("404 must count as already removed: %v", err)
	}
}

func TestRemoveManagedRepositoryWebhooksKeepsLocalIDOnTransientFailure(t *testing.T) {
	encryption := sso.NewSecretEncryption("test-session-secret")
	mux := http.NewServeMux()
	mux.HandleFunc("/api/v1/repos/acme/widget/hooks/77", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	tdb := testutils.CreateTestDB(t, true)
	t.Cleanup(func() { _ = tdb.Close() })
	handler, repoID := seedManagedForgejoRepository(t, tdb, srv.URL, encryption, "77", "78")

	err := removeManagedRepositoryWebhooks(context.Background(), handler.webhookRepo, handler.credResolver, repoID)
	if err == nil {
		t.Fatal("transient provider failure was reported as success")
	}
	if !errors.Is(err, scm.ErrProviderError) {
		t.Fatalf("error = %v, want a provider error", err)
	}
	config, err := handler.webhookRepo.GetConfig(context.Background(), repoID)
	if err != nil {
		t.Fatalf("get config: %v", err)
	}
	if config.ExternalID != "77" || config.PendingExternalID != "78" {
		t.Fatalf("local hook IDs lost after failure: external %q pending %q", config.ExternalID, config.PendingExternalID)
	}
}
