//go:build test

package v2

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"windshift/internal/auth"
	"windshift/internal/models"
	"windshift/internal/operatorcontrols"
	"windshift/internal/services"
)

// proxyTrustDiagnosticsCatalog is a catalogReader that also supplies the two
// dependencies the proxy-trust session route needs, so one newTestMux catalog
// drives the admin and operator denials.
type proxyTrustDiagnosticsCatalog struct {
	fakeCatalogs
	admin  bool
	status services.ProxyTrustStatus
	err    error
}

func (c proxyTrustDiagnosticsCatalog) IsSystemAdmin(int) (bool, error) { return c.admin, nil }

func (c proxyTrustDiagnosticsCatalog) ProxyTrust() (services.ProxyTrustStatus, error) {
	return c.status, c.err
}

func doProxyTrustSessionRequest(t *testing.T, catalog proxyTrustDiagnosticsCatalog) *httptest.ResponseRecorder {
	t.Helper()
	mux, _ := newTestMuxWithCatalog(t, false, catalog)
	req := httptest.NewRequest(http.MethodGet, "/api/v2/admin/diagnostics/proxy-trust", nil)
	req.Header.Set("X-Test-Session", "valid")
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	return rec
}

// TestProxyTrustDiagnosticsBearerRouteAllowed covers the public API exposure: an
// admin token with the operator-controls read scope reaches the same handler.
func TestProxyTrustDiagnosticsBearerRouteAllowed(t *testing.T) {
	mux, _ := newTestMuxWithCatalog(t, true, proxyTrustDiagnosticsCatalog{
		admin: true,
		status: services.ProxyTrustStatus{
			TrustMode:         "strict",
			Status:            "protected",
			AdditionalProxies: []string{},
			InvalidProxies:    []string{},
			PrivateClients:    []services.ProxyPeerObservation{},
			UnlistedProxies:   []services.ProxyPeerObservation{},
		},
	}, fakeTokens{
		user:       &models.User{ID: 42},
		token:      &models.APIToken{ID: 7},
		allow:      true,
		wantScopes: []string{auth.ScopeOperatorControlsRead},
	})
	req := httptest.NewRequest(http.MethodGet, restPrefix+"/admin/diagnostics/proxy-trust", nil)
	req.Header.Set("Authorization", "Bearer crw_valid")
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body)
	}
	var body struct {
		Data services.ProxyTrustStatus `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body.Data.Status != "protected" || body.Data.TrustMode != "strict" {
		t.Fatalf("data = %+v, want protected/strict", body.Data)
	}
	var raw struct {
		Data map[string]json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &raw); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"additional_proxies", "invalid_proxies", "private_clients", "unlisted_proxies"} {
		if got := string(raw.Data[key]); got != "[]" {
			t.Errorf("%s = %s, want []", key, got)
		}
	}
}

// TestProxyTrustDiagnosticsSessionRouteAllowed covers the canonical session read:
// an admin reaches the handler and gets the status in the documented envelope.
func TestProxyTrustDiagnosticsSessionRouteAllowed(t *testing.T) {
	rec := doProxyTrustSessionRequest(t, proxyTrustDiagnosticsCatalog{
		admin:  true,
		status: services.ProxyTrustStatus{TrustMode: "strict", Status: "protected"},
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body)
	}
	var body struct {
		Data services.ProxyTrustStatus `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body.Data.Status != "protected" || body.Data.TrustMode != "strict" {
		t.Fatalf("data = %+v, want protected/strict", body.Data)
	}
}

// TestProxyTrustDiagnosticsSessionRouteAdminDenied covers the system-admin denial
// preserved on the v2 route.
func TestProxyTrustDiagnosticsSessionRouteAdminDenied(t *testing.T) {
	rec := doProxyTrustSessionRequest(t, proxyTrustDiagnosticsCatalog{
		admin:  false,
		status: services.ProxyTrustStatus{TrustMode: "strict", Status: "protected"},
	})
	if rec.Code != http.StatusForbidden {
		t.Fatalf("status = %d, want 403; body = %s", rec.Code, rec.Body)
	}
	var body errorBody
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body.Error.Code != "insufficient_permission" {
		t.Fatalf("code = %q, want insufficient_permission", body.Error.Code)
	}
}

// TestProxyTrustDiagnosticsSessionRouteOperatorDenied covers the
// runtime-diagnostics operator denial preserved on the v2 route.
func TestProxyTrustDiagnosticsSessionRouteOperatorDenied(t *testing.T) {
	rec := doProxyTrustSessionRequest(t, proxyTrustDiagnosticsCatalog{
		admin: true,
		err:   &operatorcontrols.DeniedError{Capability: operatorcontrols.RuntimeDiagnostics},
	})
	if rec.Code != http.StatusForbidden {
		t.Fatalf("status = %d, want 403; body = %s", rec.Code, rec.Body)
	}
	var body errorBody
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body.Error.Code != "operator_restricted" {
		t.Fatalf("code = %q, want operator_restricted", body.Error.Code)
	}
}
