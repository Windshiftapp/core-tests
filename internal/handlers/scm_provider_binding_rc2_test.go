//go:build test

package handlers

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"windshift/internal/sso"
	"windshift/internal/testutils"
)

// TestUpdateProviderRefusesInstallationRebind covers the admin edit path: it
// must not write a different installation ID directly and strand the workspace
// connections that resolve credentials through this provider.
func TestUpdateProviderRefusesInstallationRebind(t *testing.T) {
	tdb := testutils.CreateTestDB(t, true)
	t.Cleanup(func() { _ = tdb.Close() })

	providerID := testutils.InsertID(t, tdb.Database, `
		INSERT INTO scm_providers (
			slug, name, provider_type, auth_method, enabled, github_app_id, github_app_installation_id
		) VALUES ('github-app-edit', 'GitHub App', 'github', 'github_app', true, '123', '111')`)
	handler := NewSCMProviderHandler(tdb.Database, "test-session-secret", "https://windshift.test")

	body := `{
		"slug": "github-app-edit",
		"name": "GitHub App",
		"provider_type": "github",
		"auth_method": "github_app",
		"enabled": true,
		"github_app_id": "123",
		"github_app_installation_id": "222"
	}`
	req := httptest.NewRequest(http.MethodPut, "/admin/scm-providers/1", strings.NewReader(body))
	req.SetPathValue("id", testutils.IntToString(providerID))
	recorder := httptest.NewRecorder()

	handler.UpdateProvider(recorder, req)
	if recorder.Code != http.StatusConflict {
		t.Fatalf("status = %d, want %d; body = %s", recorder.Code, http.StatusConflict, recorder.Body.String())
	}

	var installationID string
	if err := tdb.QueryRow(
		"SELECT COALESCE(github_app_installation_id, '') FROM scm_providers WHERE id = ?", providerID,
	).Scan(&installationID); err != nil {
		t.Fatalf("read installation id: %v", err)
	}
	if installationID != "111" {
		t.Fatalf("installation id = %q after refused rebind", installationID)
	}
}

// TestEnsureManagedWebhookWithoutBaseURLStaysPollingOnly covers production
// wiring that has no public origin configured: no remote registration may be
// attempted and issue sync must stay on the polling path.
func TestEnsureManagedWebhookWithoutBaseURLStaysPollingOnly(t *testing.T) {
	encryption := sso.NewSecretEncryption("test-session-secret")
	tdb := testutils.CreateTestDB(t, true)
	t.Cleanup(func() { _ = tdb.Close() })
	handler, repoID := seedManagedForgejoRepository(t, tdb, "https://forgejo.example", encryption, "", "")
	handler.baseURL = ""

	err := handler.EnsureManagedWebhook(context.Background(), repoID)
	if !errors.Is(err, ErrWebhookCallbackUnavailable) {
		t.Fatalf("error = %v, want ErrWebhookCallbackUnavailable", err)
	}
}

func TestEnsureManagedWebhookUsesProviderPAT(t *testing.T) {
	t.Parallel()
	var registrations, updates atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "token pat" {
			t.Error("expected Forgejo provider PAT")
		}
		switch r.Method + " " + r.URL.Path {
		case "POST /api/v1/repos/acme/widget/hooks":
			registrations.Add(1)
			w.WriteHeader(http.StatusCreated)
		case "GET /api/v1/repos/acme/widget/hooks/77":
		case "PATCH /api/v1/repos/acme/widget/hooks/77":
			updates.Add(1)
		default:
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
		}
		_, _ = w.Write([]byte(`{"id":77,"events":["push"],"active":true}`))
	}))
	t.Cleanup(srv.Close)
	tdb := testutils.CreateTestDB(t, true)
	t.Cleanup(func() { _ = tdb.Close() })
	handler, repoID := seedManagedForgejoRepository(t, tdb, srv.URL, sso.NewSecretEncryption("test-session-secret"), "", "")
	if _, err := tdb.Exec(`DELETE FROM scm_webhooks WHERE workspace_repository_id=?`, repoID); err != nil {
		t.Fatal(err)
	}
	if err := handler.EnsureManagedWebhook(t.Context(), repoID); err != nil {
		t.Fatal(err)
	}
	if err := handler.RefreshManagedWebhookEvents(t.Context(), repoID); err != nil {
		t.Fatal(err)
	}
	if registrations.Load() != 1 || updates.Load() != 1 {
		t.Fatalf("registrations=%d updates=%d", registrations.Load(), updates.Load())
	}
}

func providerInstallation(t *testing.T, tdb *testutils.TestDB, id int) string {
	t.Helper()
	var installationID string
	if err := tdb.QueryRow(
		"SELECT COALESCE(github_app_installation_id, '') FROM scm_providers WHERE id = ?", id,
	).Scan(&installationID); err != nil {
		t.Fatalf("read installation id: %v", err)
	}
	return installationID
}

func providerIsDefault(t *testing.T, tdb *testutils.TestDB, id int) bool {
	t.Helper()
	var isDefault bool
	if err := tdb.QueryRow("SELECT is_default FROM scm_providers WHERE id = ?", id).Scan(&isDefault); err != nil {
		t.Fatalf("read is_default: %v", err)
	}
	return isDefault
}

// TestUpdateProviderRollsBackBindingWhenProviderUpdateFails covers a duplicate
// slug: the new binding must not commit when the provider update is refused.
func TestUpdateProviderRollsBackBindingWhenProviderUpdateFails(t *testing.T) {
	tdb := testutils.CreateTestDB(t, true)
	t.Cleanup(func() { _ = tdb.Close() })

	testutils.InsertID(t, tdb.Database, `
		INSERT INTO scm_providers (slug, name, provider_type, auth_method, enabled)
		VALUES ('taken-slug', 'Taken', 'github', 'github_app', true)`)
	providerID := testutils.InsertID(t, tdb.Database, `
		INSERT INTO scm_providers (slug, name, provider_type, auth_method, enabled, github_app_id)
		VALUES ('editable', 'Editable', 'github', 'github_app', true, '123')`)
	handler := NewSCMProviderHandler(tdb.Database, "test-session-secret", "https://windshift.test")

	body := `{
		"slug": "taken-slug",
		"name": "Editable",
		"provider_type": "github",
		"auth_method": "github_app",
		"enabled": true,
		"github_app_id": "123",
		"github_app_installation_id": "333"
	}`
	req := httptest.NewRequest(http.MethodPut, "/admin/scm-providers/1", strings.NewReader(body))
	req.SetPathValue("id", testutils.IntToString(providerID))
	recorder := httptest.NewRecorder()

	handler.UpdateProvider(recorder, req)
	if recorder.Code != http.StatusConflict {
		t.Fatalf("status = %d, want %d; body = %s", recorder.Code, http.StatusConflict, recorder.Body.String())
	}
	if got := providerInstallation(t, tdb, providerID); got != "" {
		t.Fatalf("installation id = %q after failed provider update, want rollback", got)
	}
}

// TestUpdateProviderRefusedRebindKeepsPreviousDefault covers a refused rebind
// that also asks for default status: neither the binding nor the old default
// may change.
func TestUpdateProviderRefusedRebindKeepsPreviousDefault(t *testing.T) {
	tdb := testutils.CreateTestDB(t, true)
	t.Cleanup(func() { _ = tdb.Close() })

	defaultProviderID := testutils.InsertID(t, tdb.Database, `
		INSERT INTO scm_providers (slug, name, provider_type, auth_method, enabled, is_default)
		VALUES ('default-provider', 'Default', 'github', 'github_app', true, true)`)
	boundProviderID := testutils.InsertID(t, tdb.Database, `
		INSERT INTO scm_providers (
			slug, name, provider_type, auth_method, enabled, github_app_id, github_app_installation_id
		) VALUES ('bound-provider', 'Bound', 'github', 'github_app', true, '123', '222')`)
	handler := NewSCMProviderHandler(tdb.Database, "test-session-secret", "https://windshift.test")

	body := `{
		"slug": "bound-provider",
		"name": "Bound",
		"provider_type": "github",
		"auth_method": "github_app",
		"enabled": true,
		"is_default": true,
		"github_app_id": "123",
		"github_app_installation_id": "333"
	}`
	req := httptest.NewRequest(http.MethodPut, "/admin/scm-providers/1", strings.NewReader(body))
	req.SetPathValue("id", testutils.IntToString(boundProviderID))
	recorder := httptest.NewRecorder()

	handler.UpdateProvider(recorder, req)
	if recorder.Code != http.StatusConflict {
		t.Fatalf("status = %d, want %d; body = %s", recorder.Code, http.StatusConflict, recorder.Body.String())
	}
	if got := providerInstallation(t, tdb, boundProviderID); got != "222" {
		t.Fatalf("installation id = %q after refused rebind", got)
	}
	if !providerIsDefault(t, tdb, defaultProviderID) {
		t.Fatal("refused rebind cleared the previous default provider")
	}
	if providerIsDefault(t, tdb, boundProviderID) {
		t.Fatal("refused rebind made the target provider the default")
	}
}
