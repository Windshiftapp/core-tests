package handlers

import (
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"windshift/internal/utils"
)

// TestSSRFSafeTransportBlocksLocalTargetsWhenExplicitlyDisallowed pins the
// broker egress policy. With local connections disallowed the transport must
// refuse a loopback target even when a process-level proxy points at it, and the
// proxy hook must return nil so the environment proxy cannot become an
// unchecked alternate dial path. With local connections allowed the same
// transport must reach the target.
func TestSSRFSafeTransportBlocksLocalTargetsWhenExplicitlyDisallowed(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))
	defer server.Close()

	utils.SetAllowLocalConnections(false)
	defer utils.SetAllowLocalConnections(true)
	// A process-level proxy must not become an unchecked alternate dial path.
	t.Setenv("HTTP_PROXY", server.URL)
	t.Setenv("HTTPS_PROXY", server.URL)

	blockedTransport := ssrfSafeTransport(time.Second)
	transport, ok := blockedTransport.(*http.Transport)
	if !ok {
		t.Fatalf("ssrfSafeTransport returned %T, want *http.Transport", blockedTransport)
	}
	// The proxy hook must be wired (so HTTP(S)_PROXY works when allowed) but
	// must yield nil while local connections are disallowed.
	gateRequest, _ := http.NewRequest(http.MethodGet, "https://target.example/x", http.NoBody)
	if proxyURL, err := transport.Proxy(gateRequest); err != nil || proxyURL != nil {
		t.Fatalf("blocked-mode proxy = %v (err %v), want nil", proxyURL, err)
	}
	blockedRequest, _ := http.NewRequest(http.MethodGet, server.URL, nil)
	if response, err := blockedTransport.RoundTrip(blockedRequest); err == nil {
		_ = response.Body.Close()
		t.Fatal("SSRF-safe transport connected to a loopback target")
	}

	utils.SetAllowLocalConnections(true)
	allowedTransport := ssrfSafeTransport(time.Second)
	allowedRequest, _ := http.NewRequest(http.MethodGet, server.URL, nil)
	response, err := allowedTransport.RoundTrip(allowedRequest)
	if err != nil {
		t.Fatalf("transport with local override: %v", err)
	}
	_, _ = io.Copy(io.Discard, response.Body)
	_ = response.Body.Close()
	if response.StatusCode != http.StatusNoContent {
		t.Fatalf("status = %d, want %d", response.StatusCode, http.StatusNoContent)
	}
}
