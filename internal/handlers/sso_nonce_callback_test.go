//go:build test

package handlers

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"

	"windshift/internal/repository"
	"windshift/internal/sso"
	"windshift/internal/testutils"
)

// TestOIDCCallbackFailsClosedWithoutStoredNonce pins the callback half of the
// nonce binding: a state row written by the pre-nonce Store path (empty nonce)
// must be rejected before any token exchange, with the login-expired denial.
func TestOIDCCallbackFailsClosedWithoutStoredNonce(t *testing.T) {
	tdb := testutils.CreateTestDB(t, true)
	defer tdb.Close()

	store := sso.NewProviderStore(tdb.Database)
	provider := &sso.SSOProvider{
		Slug:         "legacy-oidc",
		Name:         "Legacy OIDC",
		ProviderType: sso.ProviderTypeOIDC,
		Enabled:      true,
		IssuerURL:    "https://idp.example.com",
		ClientID:     "client-id",
	}
	if err := store.Create(provider); err != nil {
		t.Fatalf("create provider: %v", err)
	}

	// Legacy row: the nonce column was never written.
	if err := repository.NewSSOStateRepository(tdb.Database).Store(provider.ID, "state-legacy", "", "/", false, time.Now().Add(15*time.Minute)); err != nil {
		t.Fatalf("store state: %v", err)
	}

	handler := NewSSOHandler(tdb.Database, nil, nil, nil, nil, "test-session-secret", "https://windshift.example.com", "", true, nil, false, nil)

	req := httptest.NewRequest(http.MethodGet, "/api/sso/legacy-oidc/callback?state=state-legacy&code=abc", http.NoBody)
	req.SetPathValue("slug", "legacy-oidc")
	rec := httptest.NewRecorder()
	handler.Callback(rec, req)

	if rec.Code != http.StatusFound {
		t.Fatalf("status = %d, want 302", rec.Code)
	}
	location := rec.Header().Get("Location")
	u, err := url.Parse(location)
	if err != nil {
		t.Fatalf("parse redirect %q: %v", location, err)
	}
	if got := u.Query().Get("sso_error"); got != "Login session expired. Please try signing in again." {
		t.Fatalf("sso_error = %q, want the login-expired denial", got)
	}
}
