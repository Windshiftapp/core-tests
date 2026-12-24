//go:build test

package handlers

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"
	"time"

	"github.com/fxamacker/cbor/v2"
	"github.com/go-webauthn/webauthn/protocol"
	webauthnlib "github.com/go-webauthn/webauthn/webauthn"

	"windshift/internal/auth"
	"windshift/internal/middleware"
	"windshift/internal/portalwebauthn"
	"windshift/internal/services"
	"windshift/internal/testutils"
	"windshift/internal/utils"
	wswebauthn "windshift/internal/webauthn"
)

type rolloutAuthenticator struct {
	key       *ecdsa.PrivateKey
	id        []byte
	publicKey []byte
}

func newRolloutAuthenticator(t *testing.T) rolloutAuthenticator {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	encoded, err := cbor.Marshal(map[int]any{1: 2, 3: -7, -1: 1, -2: key.X.FillBytes(make([]byte, 32)), -3: key.Y.FillBytes(make([]byte, 32))})
	if err != nil {
		t.Fatal(err)
	}
	return rolloutAuthenticator{key: key, id: []byte("rollout-test-credential"), publicKey: encoded}
}

func (a rolloutAuthenticator) response(t *testing.T, challenge string, registration bool) map[string]any {
	t.Helper()
	ceremony := "webauthn.get"
	if registration {
		ceremony = "webauthn.create"
	}
	clientData, err := json.Marshal(map[string]any{"type": ceremony, "challenge": challenge, "origin": "http://localhost"})
	if err != nil {
		t.Fatal(err)
	}
	rpHash := sha256.Sum256([]byte("localhost"))
	authData := append([]byte{}, rpHash[:]...)
	flags := byte(0x05)
	if registration {
		flags |= 0x40
	}
	authData = append(authData, flags, 0, 0, 0, 1)
	response := map[string]any{"clientDataJSON": base64.RawURLEncoding.EncodeToString(clientData)}
	if registration {
		authData = append(authData, make([]byte, 16)...)
		authData = binary.BigEndian.AppendUint16(authData, uint16(len(a.id)))
		authData = append(authData, a.id...)
		authData = append(authData, a.publicKey...)
		attestation, err := cbor.Marshal(map[string]any{"fmt": "none", "authData": authData, "attStmt": map[string]any{}})
		if err != nil {
			t.Fatal(err)
		}
		response["attestationObject"] = base64.RawURLEncoding.EncodeToString(attestation)
		response["transports"] = []string{"usb"}
	} else {
		clientHash := sha256.Sum256(clientData)
		digest := sha256.Sum256(append(append([]byte{}, authData...), clientHash[:]...))
		signature, err := ecdsa.SignASN1(rand.Reader, a.key, digest[:])
		if err != nil {
			t.Fatal(err)
		}
		response["authenticatorData"] = base64.RawURLEncoding.EncodeToString(authData)
		response["signature"] = base64.RawURLEncoding.EncodeToString(signature)
	}
	id := base64.RawURLEncoding.EncodeToString(a.id)
	return map[string]any{"id": id, "rawId": id, "type": "public-key", "response": response}
}

func rolloutHandler(t *testing.T) (*WebAuthnHandler, *auth.Session) {
	t.Helper()
	db := testutils.CreateTestDB(t, true)
	t.Cleanup(func() { _ = db.Close() })
	userID := insertWebAuthnTestUser(t, db, "rollout@example.com", "rollout", true)
	manager := auth.NewSessionManagerWithValidationCacheTTL(db, false, false, nil, "rollout-secret", "strict", 0)
	t.Cleanup(func() { _ = manager.Close() })
	config, err := wswebauthn.NewConfig(wswebauthn.Options{RPID: "localhost", RPName: "Test", Origins: []string{"http://localhost"}})
	if err != nil {
		t.Fatal(err)
	}
	permissions, err := services.NewPermissionService(db, services.PermissionCacheConfig{TTL: time.Minute, MaxCacheSize: 1, BatchSize: 10})
	if err != nil {
		t.Fatal(err)
	}
	handler := NewWebAuthnHandler(db, permissions, manager, config, utils.NewIPExtractor(false, nil))
	session, err := manager.CreateSession(userID, "198.51.100.40", "rollout", true)
	if err != nil {
		t.Fatal(err)
	}
	return handler, session
}

func rolloutRequest(t *testing.T, h *WebAuthnHandler, session *auth.Session, path string, body any, handler http.HandlerFunc, protected bool) *httptest.ResponseRecorder {
	t.Helper()
	data, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodPost, path, bytes.NewReader(data))
	req.RemoteAddr = "198.51.100.40:1234"
	if session != nil {
		req.SetPathValue("userId", strconv.Itoa(session.UserID))
		cookie := httptest.NewRecorder()
		if err := h.sessionManager.SetSessionCookie(cookie, req, session.Token, true); err != nil {
			t.Fatal(err)
		}
		for _, c := range cookie.Result().Cookies() {
			req.AddCookie(c)
		}
	}
	result := httptest.NewRecorder()
	if protected {
		middleware.NewAuthMiddleware(h.sessionManager, nil, h.db, utils.TrustPolicy{}, true).RequireAuth(handler).ServeHTTP(result, req)
	} else {
		handler.ServeHTTP(result, req)
	}
	return result
}

func rolloutChallenge(t *testing.T, response *httptest.ResponseRecorder) (string, string) {
	t.Helper()
	if response.Code != http.StatusOK {
		t.Fatalf("start: status %d, body %s", response.Code, response.Body.String())
	}
	var payload struct {
		SessionID string `json:"sessionId"`
		PublicKey struct {
			Challenge string `json:"challenge"`
		} `json:"publicKey"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &payload); err != nil {
		t.Fatal(err)
	}
	return payload.SessionID, payload.PublicKey.Challenge
}

func TestPasskeyRolloutRegistrationOptions(t *testing.T) {
	h, session := rolloutHandler(t)
	a := newRolloutAuthenticator(t)
	if err := h.credentialStore.SaveCredential(session.UserID, "Existing key", &webauthnlib.Credential{ID: a.id, PublicKey: a.publicKey, AttestationType: "none", Transport: []protocol.AuthenticatorTransport{protocol.USB}}); err != nil {
		t.Fatal(err)
	}
	response := rolloutRequest(t, h, session, "/api/users/"+strconv.Itoa(session.UserID)+"/credentials/webauthn/register/start", map[string]any{"credential_name": "Backup key"}, h.StartFIDORegistrationNew, true)
	rolloutChallenge(t, response)
	var payload struct {
		PublicKey protocol.PublicKeyCredentialCreationOptions `json:"publicKey"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &payload); err != nil {
		t.Fatal(err)
	}
	if payload.PublicKey.AuthenticatorSelection.AuthenticatorAttachment != "" {
		t.Errorf("attachment = %q; must allow both platform and roaming keys", payload.PublicKey.AuthenticatorSelection.AuthenticatorAttachment)
	}
	if len(payload.PublicKey.CredentialExcludeList) != 1 || !bytes.Equal(payload.PublicKey.CredentialExcludeList[0].CredentialID, a.id) {
		t.Errorf("exclusions = %+v; want existing credential", payload.PublicKey.CredentialExcludeList)
	}
}

func TestPasskeyRolloutEnrollmentElevatesOnlyCompletingSession(t *testing.T) {
	h, session := rolloutHandler(t)
	other, err := h.sessionManager.CreateSession(session.UserID, "198.51.100.40", "other-browser", false)
	if err != nil {
		t.Fatal(err)
	}
	expired, err := h.sessionManager.CreateSession(session.UserID, "198.51.100.40", "expired-browser", false)
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range []*auth.Session{session, other, expired} {
		if err := h.sessionManager.SetAuthPending(s.ID, auth.AuthPendingEnrollment); err != nil {
			t.Fatal(err)
		}
	}
	// Represent an abandoned enrollment whose expiry has passed before cleanup.
	if _, err := h.db.ExecWrite("UPDATE user_sessions SET expires_at = ? WHERE id = ?", time.Now().Add(-time.Hour), expired.ID); err != nil {
		t.Fatal(err)
	}
	base := "/api/users/" + strconv.Itoa(session.UserID) + "/credentials/webauthn/register/"
	start := rolloutRequest(t, h, session, base+"start", map[string]any{"credential_name": "USB key"}, h.StartFIDORegistrationNew, true)
	id, challenge := rolloutChallenge(t, start)
	a := newRolloutAuthenticator(t)
	complete := rolloutRequest(t, h, session, base+"complete", map[string]any{"sessionId": id, "credentialName": "USB key", "response": a.response(t, challenge, true)}, h.CompleteFIDORegistrationNew, true)
	if complete.Code != http.StatusCreated {
		t.Fatalf("complete: status %d, body %s", complete.Code, complete.Body.String())
	}
	validated, err := h.sessionManager.ValidateSession(session.Token, "198.51.100.40")
	if err != nil || validated.EnrollmentRequired {
		t.Fatalf("completing session = %+v, err %v", validated, err)
	}
	if validated.ExpiresAt.Before(time.Now().Add(29 * 24 * time.Hour)) {
		t.Errorf("remembered enrollment expires too early: %v", validated.ExpiresAt)
	}
	for _, s := range []*auth.Session{other, expired} {
		_, err := h.sessionManager.ValidateSession(s.Token, "198.51.100.40")
		if !errors.Is(err, auth.ErrSessionNotFound) {
			t.Errorf("unverified session %d error = %v, want revoked session", s.ID, err)
		}
	}
}

func TestPasskeyRolloutPortalRegistrationExcludesExistingCredentials(t *testing.T) {
	h, _ := rolloutHandler(t)
	customerID := testutils.InsertID(t, h.db, `INSERT INTO portal_customers (name, email) VALUES (?, ?)`, "Customer", "customer@example.test")
	config, err := portalwebauthn.NewConfig(h.config)
	if err != nil {
		t.Fatal(err)
	}
	store := portalwebauthn.NewCredentialStore(h.db)
	a := newRolloutAuthenticator(t)
	if err := store.SaveCredential(customerID, "Existing key", &webauthnlib.Credential{ID: a.id, PublicKey: a.publicKey, AttestationType: "none"}); err != nil {
		t.Fatal(err)
	}
	handler := NewPortalWebAuthnHandler(nil, config, portalwebauthn.NewSessionStore(h.db), store, portalwebauthn.NewPortalLookupStore(h.db), h.ipExtractor)
	req := httptest.NewRequest(http.MethodPost, "/api/portal/test/credentials/webauthn/register/start", bytes.NewBufferString(`{"credential_name":"Backup key"}`))
	req = req.WithContext(context.WithValue(req.Context(), middleware.ContextKeyPortalCustomerID, customerID))
	response := httptest.NewRecorder()
	handler.StartPortalRegistration(response, req)
	rolloutChallenge(t, response)
	var payload struct {
		PublicKey protocol.PublicKeyCredentialCreationOptions `json:"publicKey"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &payload); err != nil {
		t.Fatal(err)
	}
	if len(payload.PublicKey.CredentialExcludeList) != 1 || !bytes.Equal(payload.PublicKey.CredentialExcludeList[0].CredentialID, a.id) {
		t.Fatalf("exclusions = %+v; want existing portal credential", payload.PublicKey.CredentialExcludeList)
	}
}

func TestPasskeyRolloutPasswordFirstStatus(t *testing.T) {
	h, _ := rolloutHandler(t)
	policy := NewAuthPolicyHandlerWithFallback(h.db, false, nil)
	for _, tc := range []struct {
		policy  AuthPolicy
		preview bool
		want    bool
	}{
		{AuthPolicyPasswordPasskey2FA, false, true},
		{AuthPolicyPasswordPasskey2FA, true, false},
		{AuthPolicyPasskeyOnly, false, false},
		{AuthPolicyPassword, false, false},
	} {
		t.Run(string(tc.policy)+strconv.FormatBool(tc.preview), func(t *testing.T) {
			if err := policy.upsertSetting("auth_policy", string(tc.policy), "string", "test", "auth"); err != nil {
				t.Fatal(err)
			}
			if err := policy.upsertSetting("auth_policy_preview", strconv.FormatBool(tc.preview), "boolean", "test", "auth"); err != nil {
				t.Fatal(err)
			}
			response := httptest.NewRecorder()
			policy.GetPublicPolicyStatus(response, httptest.NewRequest(http.MethodGet, "/api/auth/policy/status", nil))
			var status map[string]any
			if err := json.Unmarshal(response.Body.Bytes(), &status); err != nil {
				t.Fatal(err)
			}
			if response.Code != http.StatusOK || status["password_first_required"] != tc.want {
				t.Fatalf("status = %d, body %s; want password_first_required=%v", response.Code, response.Body.String(), tc.want)
			}
		})
	}
}

func TestPasskeyRolloutPublicStatusPasskeyAvailability(t *testing.T) {
	h, session := rolloutHandler(t)
	policy := NewAuthPolicyHandlerWithFallback(h.db, false, nil)

	passkeyAvailable := func(t *testing.T) bool {
		t.Helper()
		response := httptest.NewRecorder()
		policy.GetPublicPolicyStatus(response, httptest.NewRequest(http.MethodGet, "/api/auth/policy-status", nil))
		if response.Code != http.StatusOK {
			t.Fatalf("status = %d, body %s", response.Code, response.Body.String())
		}
		var status map[string]any
		if err := json.Unmarshal(response.Body.Bytes(), &status); err != nil {
			t.Fatal(err)
		}
		available, ok := status["passkey_available"].(bool)
		if !ok {
			t.Fatalf("passkey_available missing from %s", response.Body.String())
		}
		return available
	}

	// No relying party, so no passkey ceremony can run regardless of enrolment.
	policy.SetPasskeyEnabled(false)
	if passkeyAvailable(t) {
		t.Fatal("passkey_available = true with WebAuthn disabled")
	}

	// WebAuthn is configured, but nothing is enrolled yet.
	policy.SetPasskeyEnabled(true)
	if passkeyAvailable(t) {
		t.Fatal("passkey_available = true without any enrolled passkey")
	}

	// A passkey on an inactive account cannot sign anyone in.
	inactiveID := insertWebAuthnTestUser(t, h.db, "inactive@example.com", "inactive", false)
	a := newRolloutAuthenticator(t)
	if err := h.credentialStore.SaveCredential(inactiveID, "Key", &webauthnlib.Credential{ID: []byte("inactive-credential"), PublicKey: a.publicKey, AttestationType: "none"}); err != nil {
		t.Fatal(err)
	}
	if passkeyAvailable(t) {
		t.Fatal("passkey_available = true for an inactive account's passkey")
	}

	if err := h.credentialStore.SaveCredential(session.UserID, "Key", &webauthnlib.Credential{ID: a.id, PublicKey: a.publicKey, AttestationType: "none"}); err != nil {
		t.Fatal(err)
	}
	if !passkeyAvailable(t) {
		t.Fatal("passkey_available = false with an enrolled passkey")
	}
}

func TestPasskeyRetryRequiresOriginalPasswordSession(t *testing.T) {
	t.Parallel()
	h, session := rolloutHandler(t)
	policy := NewAuthPolicyHandlerWithFallback(h.db, false, nil)
	h.SetAuthPolicyHandler(policy)
	if err := policy.upsertSetting("auth_policy", string(AuthPolicyPasswordPasskey2FA), "string", "test", "auth"); err != nil {
		t.Fatal(err)
	}
	a := newRolloutAuthenticator(t)
	if err := h.credentialStore.SaveCredential(session.UserID, "Key", &webauthnlib.Credential{ID: a.id, PublicKey: a.publicKey, AttestationType: "none"}); err != nil {
		t.Fatal(err)
	}
	if err := h.sessionManager.SetAuthPending(session.ID, auth.AuthPendingPasskeyVerification); err != nil {
		t.Fatal(err)
	}
	start := func() (string, string) {
		return rolloutChallenge(t, rolloutRequest(t, h, session, "/api/v2/auth/passkey/start", map[string]any{"email_or_username": "rollout"}, h.StartPasskeyLogin, false))
	}
	first, _ := start()
	id, challenge := start()
	if id == first {
		t.Fatal("retry reused the dismissed challenge")
	}
	body := map[string]any{"sessionId": id, "response": a.response(t, challenge, false)}
	complete := func(cookie *auth.Session) *httptest.ResponseRecorder {
		return rolloutRequest(t, h, cookie, "/api/v2/auth/passkey/complete", body, h.CompleteFIDOLoginNew, false)
	}
	assertPasskeyUnauthorized(t, complete(nil))
	if result := complete(session); result.Code != http.StatusOK {
		t.Fatalf("retry: %d %s", result.Code, result.Body.String())
	}
}

func TestPasskeyRolloutStandaloneLoginRemembersChoice(t *testing.T) {
	for _, remember := range []bool{false, true} {
		t.Run(strconv.FormatBool(remember), func(t *testing.T) {
			h, session := rolloutHandler(t)
			a := newRolloutAuthenticator(t)
			if err := h.credentialStore.SaveCredential(session.UserID, "Key", &webauthnlib.Credential{ID: a.id, PublicKey: a.publicKey, AttestationType: "none"}); err != nil {
				t.Fatal(err)
			}
			start := rolloutRequest(t, h, nil, "/api/auth/webauthn/login/start", map[string]any{"email_or_username": "rollout"}, h.StartFIDOLoginNew, false)
			id, challenge := rolloutChallenge(t, start)
			complete := rolloutRequest(t, h, nil, "/api/auth/webauthn/login/complete", map[string]any{"sessionId": id, "response": a.response(t, challenge, false), "remember_me": remember}, h.CompleteFIDOLoginNew, false)
			if complete.Code != http.StatusOK {
				t.Fatalf("login: status %d, body %s", complete.Code, complete.Body.String())
			}
			cookieRequest := httptest.NewRequest(http.MethodGet, "/api/auth/me", nil)
			duration := auth.DefaultSessionDuration
			if remember {
				duration = auth.ExtendedSessionDuration
			}
			for _, c := range complete.Result().Cookies() {
				if c.Name == auth.SessionCookieName && c.MaxAge != int(duration.Seconds()) {
					t.Errorf("cookie max age = %d, want %d", c.MaxAge, int(duration.Seconds()))
				}
				cookieRequest.AddCookie(c)
			}
			token, err := h.sessionManager.GetSessionFromRequest(cookieRequest)
			if err != nil {
				t.Fatal(err)
			}
			validated, err := h.sessionManager.ValidateSession(token, "198.51.100.40")
			if err != nil {
				t.Fatal(err)
			}
			if validated.ExpiresAt.Before(time.Now().Add(duration - time.Minute)) {
				t.Errorf("expiry = %v, want duration %v", validated.ExpiresAt, duration)
			}
		})
	}
}
