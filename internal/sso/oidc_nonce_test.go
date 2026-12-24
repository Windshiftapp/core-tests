//go:build test

package sso

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// TestWithExpectedNonceRoundTrip pins the context contract the callback uses:
// the ID-token verifier reads the nonce via rp.WithNonce(expectedNonce), so a
// context carrying a nonce must return it and a plain context must fall back to
// the empty string that leaves zitadel's default (no token nonce) in place.
func TestWithExpectedNonceRoundTrip(t *testing.T) {
	if got := expectedNonce(WithExpectedNonce(t.Context(), "n-42")); got != "n-42" {
		t.Fatalf("expected nonce n-42, got %q", got)
	}
	if got := expectedNonce(t.Context()); got != "" {
		t.Fatalf("expected empty nonce on a plain context, got %q", got)
	}
}

// TestGetAuthURLHandlerSendsNonce pins the authorization-URL half of the nonce
// flow: a nonce passed to GetAuthURLHandler must appear as the `nonce`
// authorization parameter so the IdP embeds it in the ID token. An empty nonce
// must not add the parameter at all.
func TestGetAuthURLHandlerSendsNonce(t *testing.T) {
	srv := newStubIDPServer(t)
	defer srv.Close()

	svc := NewOIDCService(make([]byte, 32))
	svc.httpClient = srv.Client()

	provider := &SSOProvider{
		ProviderType: ProviderTypeOIDC,
		IssuerURL:    srv.URL,
		ClientID:     "test-client",
		Scopes:       "openid email profile",
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	relyingParty, err := svc.CreateRelyingParty(ctx, provider, "https://example.test/callback", "test-secret")
	if err != nil {
		t.Fatalf("CreateRelyingParty: %v", err)
	}

	tests := []struct {
		name      string
		nonce     string
		wantParam bool
	}{
		{name: "nonce sent when provided", nonce: "login-nonce-abc123", wantParam: true},
		{name: "nonce omitted when empty", nonce: "", wantParam: false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			handler := svc.GetAuthURLHandler(relyingParty, func() string { return "state-xyz" }, tt.nonce)
			rec := httptest.NewRecorder()
			handler(rec, httptest.NewRequest(http.MethodGet, "/login", http.NoBody))

			if rec.Code != http.StatusFound {
				t.Fatalf("status = %d, want 302", rec.Code)
			}
			location := rec.Header().Get("Location")
			if !strings.Contains(location, "state=state-xyz") {
				t.Fatalf("state missing from auth URL: %s", location)
			}
			if gotParam := strings.Contains(location, "nonce="); gotParam != tt.wantParam {
				t.Fatalf("nonce param present=%v, want %v (URL: %s)", gotParam, tt.wantParam, location)
			}
			if tt.wantParam && !strings.Contains(location, "nonce="+tt.nonce) {
				t.Fatalf("nonce value missing from auth URL: %s", location)
			}
		})
	}
}
