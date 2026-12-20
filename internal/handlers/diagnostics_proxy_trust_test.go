package handlers

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"

	"windshift/internal/operatorcontrols"
	"windshift/internal/services"
	"windshift/internal/utils"
)

func decodeProxyTrust(t *testing.T, h *DiagnosticsHandler) services.ProxyTrustStatus {
	t.Helper()
	recorder := httptest.NewRecorder()
	h.GetProxyTrust(recorder, httptest.NewRequest("GET", "/api/admin/diagnostics/proxy-trust", nil))
	if recorder.Code != 200 {
		t.Fatalf("status = %d, body = %s", recorder.Code, recorder.Body.String())
	}
	var status services.ProxyTrustStatus
	if err := json.Unmarshal(recorder.Body.Bytes(), &status); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	return status
}

func TestDiagnosticsProxyTrustLegacyIsAffected(t *testing.T) {
	h := &DiagnosticsHandler{proxyTrust: services.ProxyTrustDiagnostics{UseProxy: true, Strict: false}}
	status := decodeProxyTrust(t, h)
	if !status.Affected {
		t.Fatalf("legacy trust must be reported as affected: %+v", status)
	}
	if status.Status != "vulnerable" || status.TrustMode != "legacy" {
		t.Fatalf("unexpected legacy status: %+v", status)
	}
	if status.Hint == "" {
		t.Fatal("affected status must carry a remediation hint")
	}
}

func TestDiagnosticsProxyTrustStrictWithUnlistedProxy(t *testing.T) {
	observer := utils.NewTrustObserver()
	observer.Record("10.0.0.60", utils.PeerKindUnlistedProxy)
	h := &DiagnosticsHandler{proxyTrust: services.ProxyTrustDiagnostics{
		UseProxy: true,
		Strict:   true,
		Observer: observer,
	}}
	status := decodeProxyTrust(t, h)
	if status.Affected {
		t.Fatalf("strict trust must not be affected: %+v", status)
	}
	if status.Status != "action_required" {
		t.Fatalf("status = %q, want action_required", status.Status)
	}
	if len(status.UnlistedProxies) != 1 || status.UnlistedProxies[0].IP != "10.0.0.60" {
		t.Fatalf("unlisted proxies = %+v, want 10.0.0.60", status.UnlistedProxies)
	}
}

func TestDiagnosticsProxyTrustStrictProtected(t *testing.T) {
	observer := utils.NewTrustObserver()
	observer.Record("10.0.0.50", utils.PeerKindPrivateClient)
	h := &DiagnosticsHandler{proxyTrust: services.ProxyTrustDiagnostics{
		UseProxy: true,
		Strict:   true,
		Observer: observer,
	}}
	status := decodeProxyTrust(t, h)
	if status.Affected || status.Status != "protected" {
		t.Fatalf("unexpected strict status: %+v", status)
	}
	if len(status.PrivateClients) != 1 || len(status.UnlistedProxies) != 0 {
		t.Fatalf("private clients = %+v, unlisted = %+v", status.PrivateClients, status.UnlistedProxies)
	}
}

func TestDiagnosticsProxyTrustDisabled(t *testing.T) {
	h := &DiagnosticsHandler{proxyTrust: services.ProxyTrustDiagnostics{UseProxy: false, Strict: false}}
	status := decodeProxyTrust(t, h)
	if status.Affected || status.Status != "disabled" {
		t.Fatalf("unexpected disabled status: %+v", status)
	}
}

// TestDiagnosticsProxyTrustLegacyPreviewsObservedPeers covers the migration
// preview: while legacy is active, the peers that strict would stop trusting are
// still reported.
func TestDiagnosticsProxyTrustLegacyPreviewsObservedPeers(t *testing.T) {
	observer := utils.NewTrustObserver()
	observer.Record("10.0.0.60", utils.PeerKindUnlistedProxy)
	h := &DiagnosticsHandler{proxyTrust: services.ProxyTrustDiagnostics{
		UseProxy: true,
		Strict:   false,
		Observer: observer,
	}}
	status := decodeProxyTrust(t, h)
	if !status.Affected || status.Status != "vulnerable" {
		t.Fatalf("unexpected legacy status: %+v", status)
	}
	if len(status.UnlistedProxies) != 1 || status.UnlistedProxies[0].IP != "10.0.0.60" {
		t.Fatalf("legacy preview = %+v, want 10.0.0.60", status.UnlistedProxies)
	}
}

// TestDiagnosticsProxyTrustReportsEffectiveAllowlist covers finding 4: the
// diagnostic must report the parsed allowlist and call out tokens that are not
// trusted, not echo the raw ADDITIONAL_PROXIES value.
func TestDiagnosticsProxyTrustReportsEffectiveAllowlist(t *testing.T) {
	h := &DiagnosticsHandler{proxyTrust: services.ProxyTrustDiagnostics{
		UseProxy:          true,
		Strict:            true,
		AdditionalProxies: []string{"10.0.0.10", "203.0.113.10"},
		InvalidProxies:    []string{"proxy.internal", "10.0.0.0/8"},
		Observer:          utils.NewTrustObserver(),
	}}
	status := decodeProxyTrust(t, h)
	if len(status.AdditionalProxies) != 2 {
		t.Fatalf("additional_proxies = %v, want the two parsed addresses", status.AdditionalProxies)
	}
	if len(status.InvalidProxies) != 2 {
		t.Fatalf("invalid_proxies = %v, want the two ignored tokens", status.InvalidProxies)
	}
	if status.Hint == "" {
		t.Fatal("ignored allowlist entries must be surfaced in the hint")
	}
	for _, token := range status.InvalidProxies {
		if !strings.Contains(status.Hint, token) {
			t.Fatalf("hint %q does not mention ignored token %q", status.Hint, token)
		}
	}
}

// TestDiagnosticsProxyTrustInvalidProxiesExplainActiveMode covers finding 4:
// the ignored-entry explanation must match the active mode instead of always
// claiming only loopback and the parsed addresses are trusted.
func TestDiagnosticsProxyTrustInvalidProxiesExplainActiveMode(t *testing.T) {
	tests := []struct {
		name        string
		cfg         services.ProxyTrustDiagnostics
		wantContain string
		wantAbsent  string
	}{
		{
			name:        "strict",
			cfg:         services.ProxyTrustDiagnostics{UseProxy: true, Strict: true, InvalidProxies: []string{"proxy.internal"}},
			wantContain: "Strict trust trusts only loopback",
			wantAbsent:  "Legacy trust still trusts",
		},
		{
			name:        "legacy",
			cfg:         services.ProxyTrustDiagnostics{UseProxy: true, Strict: false, InvalidProxies: []string{"proxy.internal"}},
			wantContain: "Legacy trust still trusts every private",
			wantAbsent:  "Strict trust trusts only loopback",
		},
		{
			name:        "disabled",
			cfg:         services.ProxyTrustDiagnostics{UseProxy: false, Strict: false, InvalidProxies: []string{"proxy.internal"}},
			wantContain: "Proxy mode is disabled, so no forwarded headers are trusted",
			wantAbsent:  "Strict trust trusts only loopback",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			h := &DiagnosticsHandler{proxyTrust: tc.cfg}
			status := decodeProxyTrust(t, h)
			if !strings.Contains(status.Hint, "proxy.internal") {
				t.Fatalf("hint %q does not name the ignored token", status.Hint)
			}
			if !strings.Contains(status.Hint, tc.wantContain) {
				t.Fatalf("hint %q does not contain %q", status.Hint, tc.wantContain)
			}
			if strings.Contains(status.Hint, tc.wantAbsent) {
				t.Fatalf("hint %q unexpectedly contains %q", status.Hint, tc.wantAbsent)
			}
		})
	}
}

// TestDiagnosticsProxyTrustReportsPerPeerTrust covers finding 2 of the latest
// review: each observed peer carries its effective trust, so the migration tab
// does not label an already-untrusted public peer as trusted.
func TestDiagnosticsProxyTrustReportsPerPeerTrust(t *testing.T) {
	observer := utils.NewTrustObserver()
	observer.Record("10.0.0.60", utils.PeerKindUnlistedProxy)
	observer.Record("198.51.100.10", utils.PeerKindUnlistedProxy)

	legacy := utils.NewTrustPolicy(true, false, nil, observer)
	status := decodeProxyTrust(t, &DiagnosticsHandler{proxyTrust: services.ProxyTrustDiagnostics{
		UseProxy: true, Strict: false, Observer: observer, Policy: legacy,
	}})
	trusted := map[string]bool{}
	for _, peer := range status.UnlistedProxies {
		trusted[peer.IP] = peer.Trusted
	}
	if !trusted["10.0.0.60"] {
		t.Fatalf("legacy private peer must be trusted: %+v", status.UnlistedProxies)
	}
	if trusted["198.51.100.10"] {
		t.Fatalf("legacy public peer must not be trusted: %+v", status.UnlistedProxies)
	}

	strict := utils.NewTrustPolicy(true, true, nil, observer)
	status = decodeProxyTrust(t, &DiagnosticsHandler{proxyTrust: services.ProxyTrustDiagnostics{
		UseProxy: true, Strict: true, Observer: observer, Policy: strict,
	}})
	for _, peer := range status.UnlistedProxies {
		if peer.Trusted {
			t.Fatalf("strict peer %s must not be trusted", peer.IP)
		}
	}
}

// TestDiagnosticsProxyTrustHonorsRuntimeDiagnosticsGate covers finding 7: the
// process-local network observations are gated like the other runtime
// diagnostics endpoints.
func TestDiagnosticsProxyTrustHonorsRuntimeDiagnosticsGate(t *testing.T) {
	controls, err := operatorcontrols.New(operatorcontrols.Policy{
		Deny: []operatorcontrols.Capability{operatorcontrols.RuntimeDiagnostics},
	})
	if err != nil {
		t.Fatalf("build controls: %v", err)
	}
	h := &DiagnosticsHandler{
		proxyTrust: services.ProxyTrustDiagnostics{Controls: controls, UseProxy: true, Strict: true, Observer: utils.NewTrustObserver()},
	}
	recorder := httptest.NewRecorder()
	h.GetProxyTrust(recorder, httptest.NewRequest("GET", "/api/admin/diagnostics/proxy-trust", nil))
	if recorder.Code == 200 {
		t.Fatalf("runtime diagnostics denial returned 200: %s", recorder.Body.String())
	}
}

// TestDiagnosticsProxyTrustEncodesEmptyLists keeps the JSON arrays non-null so a
// schema-validating client accepts a correctly configured deployment.
func TestDiagnosticsProxyTrustEncodesEmptyLists(t *testing.T) {
	h := &DiagnosticsHandler{proxyTrust: services.ProxyTrustDiagnostics{
		UseProxy: true,
		Strict:   true,
		Observer: utils.NewTrustObserver(),
	}}
	recorder := httptest.NewRecorder()
	h.GetProxyTrust(recorder, httptest.NewRequest("GET", "/api/admin/diagnostics/proxy-trust", nil))
	if recorder.Code != 200 {
		t.Fatalf("status = %d, body = %s", recorder.Code, recorder.Body.String())
	}
	var body map[string]json.RawMessage
	if err := json.Unmarshal(recorder.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	for _, key := range []string{"additional_proxies", "invalid_proxies", "private_clients", "unlisted_proxies"} {
		if got := string(body[key]); got != "[]" {
			t.Errorf("%s = %s, want []", key, got)
		}
	}
}
