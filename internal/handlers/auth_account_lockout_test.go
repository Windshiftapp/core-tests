//go:build test

package handlers

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"golang.org/x/crypto/bcrypt"

	"windshift/internal/testutils"
)

// accountLockoutAttempts mirrors the first per-account lockout threshold. It is
// deliberately higher than the per-IP threshold so rotating addresses cannot
// lock an account with the same handful of failures that locks one address.
const accountLockoutAttempts = 5

func performPasswordLoginFrom(t *testing.T, handler *AuthHandler, username, password, remoteAddr string) (*httptest.ResponseRecorder, []*http.Cookie) {
	t.Helper()
	body, _ := json.Marshal(LoginRequest{EmailOrUsername: username, Password: password})
	request := httptest.NewRequest(http.MethodPost, "/api/auth/login", bytes.NewReader(body))
	request.RemoteAddr = remoteAddr
	response := httptest.NewRecorder()
	handler.Login(response, request)
	return response, response.Result().Cookies()
}

// TestAccountLockoutAcrossRotatingIPs covers the 0.9.7 acceptance criterion:
// failures for one account from rotating source addresses lock that account,
// while another account on another address can still sign in. The locked
// rejection is the same generic 401 as a wrong password so it does not reveal
// whether the account exists.
func TestAccountLockoutAcrossRotatingIPs(t *testing.T) {
	tdb := testutils.CreateTestDB(t, true)
	password := "correct horse battery staple"
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		t.Fatalf("GenerateFromPassword: %v", err)
	}
	insertAuthTestUser(t, tdb.DB, "locked-account@example.com", "locked-account", string(hash))
	insertAuthTestUser(t, tdb.DB, "other-account@example.com", "other-account", string(hash))
	handler := newPasswordAuthHandler(t, tdb.DB)

	for i := 0; i < accountLockoutAttempts; i++ {
		response, _ := performPasswordLoginFrom(t, handler, "locked-account", "wrong password", fmt.Sprintf("198.51.100.%d:1234", i+1))
		if response.Code != http.StatusUnauthorized {
			t.Fatalf("failure %d status = %d, want 401; body=%s", i+1, response.Code, response.Body.String())
		}
	}

	// The correct password is still rejected while the account cooldown is
	// active, and the response stays indistinguishable from a wrong password.
	response, cookies := performPasswordLoginFrom(t, handler, "locked-account", password, "198.51.100.100:1234")
	if response.Code != http.StatusUnauthorized {
		t.Fatalf("locked account correct password status = %d, want 401; body=%s", response.Code, response.Body.String())
	}
	if len(cookies) != 0 {
		t.Fatal("locked account received a session cookie")
	}

	// Another account from another address is unaffected.
	response, cookies = performPasswordLoginFrom(t, handler, "other-account", password, "198.51.100.101:1234")
	if response.Code != http.StatusOK {
		t.Fatalf("unrelated account status = %d, want 200; body=%s", response.Code, response.Body.String())
	}
	if len(cookies) == 0 {
		t.Fatal("unrelated account received no session cookie")
	}
}

// TestSuccessfulLoginClearsAccountFailures proves the handler clears the
// per-account counter after a valid password, so a user who mistypes a few
// times does not stay one failure away from a lockout.
func TestSuccessfulLoginClearsAccountFailures(t *testing.T) {
	tdb := testutils.CreateTestDB(t, true)
	password := "correct horse battery staple"
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		t.Fatalf("GenerateFromPassword: %v", err)
	}
	insertAuthTestUser(t, tdb.DB, "clears-failures@example.com", "clears-failures", string(hash))
	handler := newPasswordAuthHandler(t, tdb.DB)

	for i := 0; i < accountLockoutAttempts-1; i++ {
		response, _ := performPasswordLoginFrom(t, handler, "clears-failures", "wrong password", fmt.Sprintf("198.51.100.%d:1234", i+1))
		if response.Code != http.StatusUnauthorized {
			t.Fatalf("failure %d status = %d, want 401; body=%s", i+1, response.Code, response.Body.String())
		}
	}

	response, cookies := performPasswordLoginFrom(t, handler, "clears-failures", password, "198.51.100.100:1234")
	if response.Code != http.StatusOK || len(cookies) == 0 {
		t.Fatalf("successful login status = %d, want 200; body=%s", response.Code, response.Body.String())
	}

	// One more failure must not lock the account if the success reset the
	// counter. Without the reset this would be the threshold-th failure.
	response, _ = performPasswordLoginFrom(t, handler, "clears-failures", "wrong password", "198.51.100.101:1234")
	if response.Code != http.StatusUnauthorized {
		t.Fatalf("post-success failure status = %d, want 401; body=%s", response.Code, response.Body.String())
	}
	response, cookies = performPasswordLoginFrom(t, handler, "clears-failures", password, "198.51.100.102:1234")
	if response.Code != http.StatusOK || len(cookies) == 0 {
		t.Fatalf("correct password after one post-success failure status = %d, want 200; body=%s", response.Code, response.Body.String())
	}
}
