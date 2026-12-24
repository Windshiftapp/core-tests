//go:build test

package middleware

import (
	"context"
	"net/http/httptest"
	"testing"

	"windshift/internal/utils"
)

// TestClientIPResolvesOncePerRequest covers the "Requests counts resolver calls"
// finding: the first resolution records the observation and stores it on the
// request, and later callers reuse it instead of recording the same peer again.
func TestClientIPResolvesOncePerRequest(t *testing.T) {
	observer := utils.NewTrustObserver()
	am := &AuthMiddleware{trust: utils.NewTrustPolicy(true, true, nil, observer)}

	r := httptest.NewRequest("GET", "/", nil)
	r.RemoteAddr = "203.0.113.9:1234"
	r.Header.Set("X-Forwarded-For", "10.0.0.1")

	first := am.clientIP(r)
	r = r.WithContext(context.WithValue(r.Context(), ContextKeyClientIP, first))
	if second := am.clientIP(r); second != first {
		t.Fatalf("clientIP() = %q then %q, want the same value", first, second)
	}
	if got := observer.Snapshot(); len(got) != 1 {
		t.Fatalf("observer recorded %d peers, want 1: %+v", len(got), got)
	}
}
