//go:build test

package repository

import (
	"testing"
	"time"

	"windshift/internal/testutils"
)

// TestSSOStateRepositoryNonceRoundTrip pins the OIDC nonce persistence: the
// StoreOIDC path writes the nonce with the state row and GetValid returns it on
// the callback lookup, while the SAML Store path leaves it empty so a SAML
// callback is never required to present a token nonce.
func TestSSOStateRepositoryNonceRoundTrip(t *testing.T) {
	tdb := testutils.CreateTestDB(t, true)
	defer tdb.Close()

	providerID := testutils.InsertID(t, tdb.Database, `
		INSERT INTO sso_providers (slug, name, provider_type, enabled)
		VALUES ('oidc-nonce', 'OIDC Nonce', 'oidc', true)
	`)

	repo := NewSSOStateRepository(tdb.Database)
	now := time.Now().UTC().Truncate(time.Second)

	if err := repo.StoreOIDC(providerID, "oidc-state", "the-nonce", "/after-login", true, now.Add(15*time.Minute)); err != nil {
		t.Fatalf("StoreOIDC: %v", err)
	}
	oidcToken, err := repo.GetValid("oidc-state", providerID, now)
	if err != nil {
		t.Fatalf("GetValid (oidc): %v", err)
	}
	if oidcToken.Nonce != "the-nonce" {
		t.Fatalf("nonce = %q, want the-nonce", oidcToken.Nonce)
	}
	if !oidcToken.RememberMe || oidcToken.RedirectURI != "/after-login" {
		t.Fatalf("oidc token metadata = %+v", oidcToken)
	}

	if err := repo.Store(providerID, "saml-state", "saml-request-id", "/saml", false, now.Add(15*time.Minute)); err != nil {
		t.Fatalf("Store (saml): %v", err)
	}
	samlToken, err := repo.GetValid("saml-state", providerID, now)
	if err != nil {
		t.Fatalf("GetValid (saml): %v", err)
	}
	if samlToken.Nonce != "" {
		t.Fatalf("SAML nonce = %q, want empty", samlToken.Nonce)
	}
	if samlToken.RequestID != "saml-request-id" {
		t.Fatalf("SAML request id = %q, want saml-request-id", samlToken.RequestID)
	}
}
