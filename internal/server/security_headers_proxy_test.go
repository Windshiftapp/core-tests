//go:build test

package server

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"windshift/internal/utils"
)

// TestSecurityHeadersTrustForwardedProtoFromIPv6LoopbackPeer guards finding 6:
// the security-header peer parser must strip IPv6 brackets, or HSTS disagrees
// with the cookie Secure flag and client attribution for the same request.
func TestSecurityHeadersTrustForwardedProtoFromIPv6LoopbackPeer(t *testing.T) {
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
	handler := createSecurityHeadersWithTrust(false, utils.TrustPolicy{UseProxy: true, Strict: true}, nil, nil)(next)

	recorder := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodGet, "/", nil)
	request.RemoteAddr = "[::1]:54321"
	request.Header.Set("X-Forwarded-Proto", "https")
	handler.ServeHTTP(recorder, request)

	if got := recorder.Header().Get("Strict-Transport-Security"); got == "" {
		t.Fatal("IPv6 loopback proxy did not get HSTS; PeerIP must strip brackets")
	}
}
