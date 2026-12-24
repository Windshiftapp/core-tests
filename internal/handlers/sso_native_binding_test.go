//go:build test

package handlers

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"windshift/internal/auth"
	"windshift/internal/repository"
	"windshift/internal/testutils"
)

func TestNativeSSOBoundExchange(t *testing.T) {
	tdb := testutils.CreateTestDB(t, true)
	t.Cleanup(func() { _ = tdb.Close() })
	manager := auth.NewSessionManagerWithValidationCacheTTL(tdb.Database, false, false, nil,
		"test-cookie-secret", "strict", auth.DefaultSessionValidationCacheTTL)
	h := &SSOHandler{db: tdb.Database, sessionManager: manager}

	verifier := base64.RawURLEncoding.EncodeToString(bytes.Repeat([]byte{1}, 32))
	wrongVerifier := base64.RawURLEncoding.EncodeToString(bytes.Repeat([]byte{2}, 32))
	digest := sha256.Sum256([]byte(verifier))
	challenge := base64.RawURLEncoding.EncodeToString(digest[:])
	const token = "opaque-test-session"
	expiry := time.Now().Add(time.Hour).UTC().Truncate(time.Second)
	code, err := h.issueNativeAuthCode(token, expiry, challenge)
	if err != nil {
		t.Fatal(err)
	}

	exchange := func(code, verifier string) *httptest.ResponseRecorder {
		t.Helper()
		payload, err := json.Marshal(map[string]string{"code": code, "code_verifier": verifier})
		if err != nil {
			t.Fatal(err)
		}
		rec := httptest.NewRecorder()
		request := httptest.NewRequest(http.MethodPost, "/api/auth/native/exchange", bytes.NewReader(payload))
		request.Header.Set("Content-Type", "application/json")
		h.NativeExchange(rec, request)
		return rec
	}
	deny := func(rec *httptest.ResponseRecorder) {
		t.Helper()
		if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "invalid or expired code") {
			t.Fatalf("exchange = %d %s, want invalid or expired code", rec.Code, rec.Body)
		}
	}
	allow := func(rec *httptest.ResponseRecorder) {
		t.Helper()
		if rec.Code != http.StatusOK {
			t.Fatalf("exchange = %d %s, want 200", rec.Code, rec.Body)
		}
		if got := rec.Header().Get("Cache-Control"); got != "no-store" {
			t.Fatalf("Cache-Control = %q, want no-store", got)
		}
		var result nativeExchangeResponse
		if err := json.Unmarshal(rec.Body.Bytes(), &result); err != nil {
			t.Fatal(err)
		}
		if result.CookieName != auth.SessionCookieName || !result.ExpiresAt.Equal(expiry) {
			t.Fatalf("unexpected cookie name or expiration: %q, %v", result.CookieName, result.ExpiresAt)
		}
		request := httptest.NewRequest(http.MethodGet, "/api/v2/users/me", nil)
		request.AddCookie(&http.Cookie{Name: result.CookieName, Value: result.CookieValue})
		if decoded, err := manager.GetSessionFromCookie(request); decoded != token || err != nil {
			t.Fatalf("returned cookie did not decode to the bound session: %v", err)
		}
	}

	deny(exchange(code, ""))
	deny(exchange(code, wrongVerifier))
	deny(exchange(nativeAuthLookupKey(code, challenge), ""))
	allow(exchange(code, verifier))
	deny(exchange(code, verifier))

	const expired = "abcdefabcdefabcdefabcdefabcdefabcdefabcdefabcdef"
	repo := repository.NewNativeAuthRepository(tdb.Database)
	if err := repo.Store(nativeAuthLookupKey(expired, challenge), token, expiry, expiry.Add(-2*time.Hour)); err != nil {
		t.Fatal(err)
	}
	deny(exchange(expired, verifier))

	legacy, err := h.issueNativeAuthCode(token, expiry, "")
	if err != nil {
		t.Fatal(err)
	}
	deny(exchange(legacy, verifier))
	allow(exchange(legacy, ""))
	deny(exchange(legacy, ""))
}

func TestNativeSSOBindingRecord(t *testing.T) {
	valid := base64.RawURLEncoding.EncodeToString(make([]byte, 32))
	binding := nativeSSOBinding{challenge: valid, state: valid}
	record := binding.redirectRecord()
	if got, ok := parseNativeSSOBinding(record); !ok || got != binding {
		t.Fatalf("binding round-trip = %#v, %v", got, ok)
	}
	for _, invalid := range []string{nativeRedirectURI, record + "&state=" + valid, record + "#fragment",
		strings.Replace(record, "oauth/", "elsewhere/", 1)} {
		if _, ok := parseNativeSSOBinding(invalid); ok {
			t.Errorf("accepted invalid native binding record %q", invalid)
		}
	}
}
