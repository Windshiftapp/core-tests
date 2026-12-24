//go:build test

package v2

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
	"windshift/internal/ratelimit"
)

type passkeyLoginStub struct {
	called int
	deny   bool
}

type passkeyDeniedLimiter struct{}

func (passkeyDeniedLimiter) Decide(*http.Request) (ratelimit.Result, bool) {
	return ratelimit.Result{Allowed: false, Limit: 1, RetryAfter: time.Minute}, true
}

func (s *passkeyLoginStub) StartPasskeyLogin(w http.ResponseWriter, r *http.Request) {
	s.called++
	if s.deny {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"error":"Authentication required","code":"UNAUTHORIZED"}`))
		return
	}
	http.SetCookie(w, &http.Cookie{Name: "session", Value: "verified", HttpOnly: true})
	_, _ = w.Write([]byte(`{"sessionId":"challenge","publicKey":{"challenge":"YQ"}}`))
}

func (s *passkeyLoginStub) CompleteFIDOLoginNew(w http.ResponseWriter, r *http.Request) {
	s.StartPasskeyLogin(w, r)
}

func TestPasskeyLoginV2Transport(t *testing.T) {
	for _, scenario := range []string{"success", "policy denial", "CSRF denial", "rate limited", "unavailable"} {
		t.Run(scenario, func(t *testing.T) {
			stub := &passkeyLoginStub{deny: scenario == "policy denial"}
			deps := Deps{PasskeyLogin: stub, CSRF: fixedCSRF(scenario != "CSRF denial")}
			if scenario == "unavailable" {
				deps.PasskeyLogin = nil
			}
			if scenario == "rate limited" {
				deps.PasskeyLoginLimiter = passkeyDeniedLimiter{}
			}
			builder := &routeBuilder{}
			registerPasskeyLoginRoutes(builder, deps)
			for _, route := range builder.routes {
				if route.Auth != AuthPublic || route.Exposure != ExposureSession {
					t.Fatalf("route boundary = %+v", route.Route)
				}
				request := httptest.NewRequest(http.MethodPost, "/api/v2"+route.Path, nil)
				request.Header.Set("X-Request-ID", "passkey-transport")
				response := httptest.NewRecorder()
				Adapt(route.handler).ServeHTTP(response, request)
				if scenario == "success" {
					if response.Code != http.StatusOK || response.Body.String() != `{"sessionId":"challenge","publicKey":{"challenge":"YQ"}}` {
						t.Fatalf("response = %d %s", response.Code, response.Body.String())
					}
					if len(response.Result().Cookies()) != 1 || response.Header().Get("Cache-Control") != "private, no-store" {
						t.Fatalf("headers = %+v", response.Header())
					}
					continue
				}
				wantStatus, wantCode, wantMessage := http.StatusUnauthorized, "passkey_login_failed", "Authentication required"
				if scenario == "CSRF denial" {
					wantStatus, wantCode, wantMessage = http.StatusForbidden, "csrf_failed", "Cross-site request blocked"
				}
				if scenario == "unavailable" {
					wantStatus, wantCode, wantMessage = http.StatusNotFound, "not_found", "Passkey login is unavailable"
				}
				if scenario == "rate limited" {
					wantStatus, wantCode, wantMessage = http.StatusTooManyRequests, "rate_limited", "Rate limit exceeded"
					if response.Header().Get("Retry-After") != "60" {
						t.Fatalf("Retry-After = %q", response.Header().Get("Retry-After"))
					}
				}
				var body errorBody
				if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
					t.Fatal(err)
				}
				if response.Code != wantStatus || body.Error.Code != wantCode || body.Error.Message != wantMessage || body.RequestID != "passkey-transport" || len(response.Result().Cookies()) != 0 {
					t.Fatalf("response = %d %s headers=%v", response.Code, response.Body.String(), response.Header())
				}
			}
			if (scenario == "CSRF denial" || scenario == "unavailable" || scenario == "rate limited") && stub.called != 0 {
				t.Fatal("denied request reached login handler")
			}
		})
	}
}
