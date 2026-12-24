//go:build test

package handlers

import (
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"

	webauthnlib "github.com/go-webauthn/webauthn/webauthn"
	"windshift/internal/testutils"
)

func assertPasskeyUnauthorized(t *testing.T, response *httptest.ResponseRecorder) {
	t.Helper()
	var body struct {
		Error string `json:"error"`
		Code  string `json:"code"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if response.Code != http.StatusUnauthorized || body.Code != "UNAUTHORIZED" || body.Error != "Authentication required" || len(response.Result().Cookies()) != 0 {
		t.Fatalf("denial = %d %s headers=%v", response.Code, response.Body.String(), response.Header())
	}
}

func TestDiscoverablePasskeyLogin(t *testing.T) {
	for _, scenario := range []string{"success", "wrong owner", "missing handle", "inactive", "agent", "password first", "SSO only", "policy changed"} {
		t.Run(scenario, func(t *testing.T) {
			h, session := rolloutHandler(t)
			a := newRolloutAuthenticator(t)
			ownerID := session.UserID
			if scenario == "agent" {
				ownerID = int(testutils.InsertID(t, h.db, `INSERT INTO users (email, username, first_name, last_name, is_active, is_agent) VALUES (?, ?, ?, ?, true, true)`, "agent@example.test", "agent", "Agent", "Test"))
			}
			if err := h.credentialStore.SaveCredential(ownerID, "Passkey", &webauthnlib.Credential{ID: a.id, PublicKey: a.publicKey, AttestationType: "none"}); err != nil {
				t.Fatal(err)
			}
			policy := NewAuthPolicyHandlerWithFallback(h.db, false, nil)
			h.SetAuthPolicyHandler(policy)
			if scenario == "password first" || scenario == "SSO only" {
				value := AuthPolicyPasswordPasskey2FA
				if scenario == "SSO only" {
					value = AuthPolicySSOPrimary
				}
				if err := policy.upsertSetting("auth_policy", string(value), "string", "test", "auth"); err != nil {
					t.Fatal(err)
				}
			}
			start := rolloutRequest(t, h, nil, "/api/v2/auth/passkey/start", map[string]any{}, h.StartPasskeyLogin, false)
			if scenario == "password first" || scenario == "SSO only" {
				assertPasskeyUnauthorized(t, start)
				return
			}
			id, challenge := rolloutChallenge(t, start)
			var options struct {
				PublicKey struct {
					AllowCredentials []any `json:"allowCredentials"`
				} `json:"publicKey"`
			}
			if err := json.Unmarshal(start.Body.Bytes(), &options); err != nil {
				t.Fatal(err)
			}
			if len(options.PublicKey.AllowCredentials) != 0 {
				t.Fatalf("discoverable challenge must not expose accounts: %s", start.Body.String())
			}
			response := a.response(t, challenge, false)
			handle := strconv.Itoa(ownerID)
			if scenario == "wrong owner" {
				handle = strconv.Itoa(insertWebAuthnTestUser(t, h.db, "other@example.test", "other", true))
			}
			if scenario != "missing handle" {
				response["response"].(map[string]any)["userHandle"] = base64.RawURLEncoding.EncodeToString([]byte(handle))
			}
			if scenario == "inactive" {
				if _, err := h.db.ExecWrite("UPDATE users SET is_active = false WHERE id = ?", session.UserID); err != nil {
					t.Fatal(err)
				}
			}
			if scenario == "policy changed" {
				if err := policy.upsertSetting("auth_policy", string(AuthPolicyPasswordPasskey2FA), "string", "test", "auth"); err != nil {
					t.Fatal(err)
				}
			}
			complete := rolloutRequest(t, h, nil, "/api/v2/auth/passkey/complete", map[string]any{"sessionId": id, "response": response, "remember_me": true}, h.CompleteFIDOLoginNew, false)
			if scenario != "success" {
				assertPasskeyUnauthorized(t, complete)
				return
			}
			if complete.Code != http.StatusOK {
				t.Fatalf("complete = %d %s", complete.Code, complete.Body.String())
			}
			var result struct {
				Status string `json:"status"`
				User   struct {
					ID int `json:"id"`
				} `json:"user"`
			}
			if err := json.Unmarshal(complete.Body.Bytes(), &result); err != nil {
				t.Fatal(err)
			}
			if result.Status != "success" || result.User.ID != session.UserID {
				t.Fatalf("login result = %+v", result)
			}
			cookies := complete.Result().Cookies()
			if len(cookies) != 1 || cookies[0].MaxAge < 29*24*60*60 {
				t.Fatalf("remembered cookie = %+v", cookies)
			}
			request := httptest.NewRequest(http.MethodGet, "/api/auth/me", nil)
			request.AddCookie(cookies[0])
			token, err := h.sessionManager.GetSessionFromRequest(request)
			if err != nil {
				t.Fatal(err)
			}
			authenticated, err := h.sessionManager.ValidateSession(token, "198.51.100.40")
			if err != nil {
				t.Fatal(err)
			}
			if authenticated.UserID != session.UserID || authenticated.EnrollmentRequired {
				t.Fatalf("session = %+v", authenticated)
			}
			replay := rolloutRequest(t, h, nil, "/api/v2/auth/passkey/complete", map[string]any{"sessionId": id, "response": response}, h.CompleteFIDOLoginNew, false)
			if replay.Code != http.StatusBadRequest || len(replay.Result().Cookies()) != 0 {
				t.Fatalf("replay = %d %s", replay.Code, replay.Body.String())
			}
		})
	}
}
