//go:build test

package ratelimit

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func allowHandler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	})
}

// A nil key function is the passthrough used for surfaces that must not be
// limited, for example login when the deployment disables IP rate limiting.
func TestLimitWithoutKeyPassesEveryRequest(t *testing.T) {
	limiter := New(5.0/60.0, 1, nil)
	defer limiter.Stop()
	handler := limiter.Limit(allowHandler())

	for attempt := 0; attempt < 5; attempt++ {
		recorder := httptest.NewRecorder()
		handler.ServeHTTP(recorder, httptest.NewRequest(http.MethodPost, "/api/auth/login", nil))
		if recorder.Code != http.StatusNoContent {
			t.Fatalf("request %d: status %d, want %d", attempt, recorder.Code, http.StatusNoContent)
		}
	}
}

func TestLimitE2EDisablePassesEveryRequest(t *testing.T) {
	t.Setenv(E2EDisableEnv, "1")
	key := func(*http.Request) (Key, bool) { return UserKey(1), true }
	limiter := New(0, 1, key)
	defer limiter.Stop()
	handler := limiter.Limit(allowHandler())

	for attempt := 0; attempt < 5; attempt++ {
		recorder := httptest.NewRecorder()
		handler.ServeHTTP(recorder, httptest.NewRequest(http.MethodPost, "/api/auth/login", nil))
		if recorder.Code != http.StatusNoContent {
			t.Fatalf("request %d: status %d, want passthrough while %s=1", attempt, recorder.Code, E2EDisableEnv)
		}
	}
}

// Guards the two tests above: with a key and the e2e switch off the bucket
// still rejects once the burst is spent, and the rejection stays actionable.
func TestLimitWithKeyRejectsAfterBurst(t *testing.T) {
	t.Setenv(E2EDisableEnv, "0")
	key := func(*http.Request) (Key, bool) { return UserKey(1), true }
	limiter := New(0, 1, key)
	defer limiter.Stop()
	handler := limiter.Limit(allowHandler())

	first := httptest.NewRecorder()
	handler.ServeHTTP(first, httptest.NewRequest(http.MethodPost, "/api/auth/login", nil))
	if first.Code != http.StatusNoContent {
		t.Fatalf("first request: status %d, want %d", first.Code, http.StatusNoContent)
	}

	second := httptest.NewRecorder()
	handler.ServeHTTP(second, httptest.NewRequest(http.MethodPost, "/api/auth/login", nil))
	if second.Code != http.StatusTooManyRequests {
		t.Fatalf("second request: status %d, want %d", second.Code, http.StatusTooManyRequests)
	}
	if second.Header().Get("Retry-After") == "" {
		t.Fatal("rate-limited response has no Retry-After header")
	}
}
