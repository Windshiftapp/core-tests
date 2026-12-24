//go:build test

package utils

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

// TestOutboundClientsRefuseLocalTargetsWhenDisallowed pins the shared SSRF
// policy for the generic outbound clients. NewHTTPClient (Notion, Todoist,
// email OAuth, plugin http_fetch, the runner control plane) and
// NewSSRFSafeHTTPClient must both refuse a loopback destination once local
// connections are disallowed, so an integration cannot be pointed at internal
// services. With local connections allowed the same clients must connect.
func TestOutboundClientsRefuseLocalTargetsWhenDisallowed(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))
	defer server.Close()

	SetAllowLocalConnections(false)
	t.Cleanup(func() { SetAllowLocalConnections(true) })

	for _, tc := range []struct {
		name   string
		client *http.Client
	}{
		{name: "NewHTTPClient", client: NewHTTPClient(time.Second)},
		{name: "NewSSRFSafeHTTPClient", client: NewSSRFSafeHTTPClient(time.Second)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			resp, err := tc.client.Do(mustLocalRequest(t, server.URL))
			if err == nil {
				_ = resp.Body.Close()
				t.Fatalf("%s connected to a loopback target with local connections disallowed", tc.name)
			}
		})
	}

	SetAllowLocalConnections(true)
	resp, err := NewHTTPClient(time.Second).Do(mustLocalRequest(t, server.URL))
	if err != nil {
		t.Fatalf("NewHTTPClient with local connections allowed: %v", err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("status = %d, want %d", resp.StatusCode, http.StatusNoContent)
	}
}

func mustLocalRequest(t *testing.T, url string) *http.Request {
	t.Helper()
	req, err := http.NewRequest(http.MethodGet, url, http.NoBody)
	if err != nil {
		t.Fatalf("build request: %v", err)
	}
	return req
}
