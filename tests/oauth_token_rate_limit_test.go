package tests

import (
	"net/http"
	"testing"

	"windshift/internal/server"
)

func TestOAuthTokenRateLimitByIPWithIPRateLimitDisabled(t *testing.T) {
	t.Setenv("WINDSHIFT_E2E_DISABLE_RATE_LIMITS", "0")
	ts, _ := StartTestServerWithConfig(t, GetDBType(), func(cfg *server.Config) {
		cfg.DisableIPRateLimit = true
		cfg.UseProxy = true
	})

	postToken := func(ip string) *http.Response {
		t.Helper()
		return makeRequest(t, http.MethodPost, ts.APIBase+"/oauth/token", "",
			map[string]string{"grant_type": "unsupported"}, map[string]string{"X-Forwarded-For": ip})
	}
	expectGrantValidation := func(ip string) {
		t.Helper()
		resp := postToken(ip)
		defer resp.Body.Close()
		AssertStatusCode(t, resp, http.StatusBadRequest)
		var body struct{ Error string }
		DecodeJSON(t, resp, &body)
		if body.Error != "unsupported_grant_type" {
			t.Fatalf("token error for %s = %q, want unsupported_grant_type", ip, body.Error)
		}
	}

	const clientIP = "192.0.2.1"
	for range 30 {
		expectGrantValidation(clientIP)
	}
	resp := postToken(clientIP)
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusTooManyRequests {
		t.Fatalf("31st unauthenticated token request status = %d, want 429", resp.StatusCode)
	}
	if resp.Header.Get("Retry-After") == "" {
		t.Fatal("429 missing Retry-After")
	}
	var body struct{ Code string }
	DecodeJSON(t, resp, &body)
	if body.Code != "RATE_LIMITED" {
		t.Fatalf("429 code = %q, want RATE_LIMITED", body.Code)
	}
	expectGrantValidation("192.0.2.2")
}
