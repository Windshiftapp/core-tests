//go:build test

package handlers

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"strings"
	"testing"
	"time"

	"windshift/internal/auth"
	"windshift/internal/repository"
	"windshift/internal/sso"
	"windshift/internal/testutils"
	"windshift/internal/utils"

	"golang.org/x/oauth2"
)

func TestGitHubProviderCreateAndUpdate(t *testing.T) {
	tdb := testutils.CreateTestDB(t, true)
	defer tdb.Close()
	h := NewSSOHandler(tdb.Database, nil, nil, nil, nil, "github-test-secret", "https://windshift.example.com", "", false, nil, false, nil)
	req := httptest.NewRequest(http.MethodPost, "/api/sso/providers", strings.NewReader(`{"slug":"github","name":"GitHub","provider_type":"github","client_id":"client","client_secret":"secret","enabled":true,"auto_provision_users":true,"github_organization":"Windshiftapp"}`))
	rec := httptest.NewRecorder()
	h.CreateProvider(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create status = %d, body = %s", rec.Code, rec.Body.String())
	}
	var response map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &response); err != nil {
		t.Fatal(err)
	}
	if response["provider_type"] != "github" || response["github_organization"] != "Windshiftapp" || response["auto_provision_users"] != true || response["has_client_secret"] != true {
		t.Fatalf("unexpected provider: %#v", response)
	}
	if _, ok := response["client_secret"]; ok {
		t.Fatal("response exposes client secret")
	}
	provider, err := h.providerStore.GetBySlug("github")
	if err != nil {
		t.Fatal(err)
	}
	secret, err := h.encryption.Decrypt(provider.ClientSecretEncrypted)
	if err != nil || secret != "secret" {
		t.Fatalf("stored secret = %q, error = %v", secret, err)
	}
	req = httptest.NewRequest(http.MethodPut, "/api/sso/providers/1", strings.NewReader(`{"github_organization":"","auto_provision_users":false}`))
	req.SetPathValue("id", "1")
	rec = httptest.NewRecorder()
	h.UpdateProvider(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("update status = %d: %s", rec.Code, rec.Body.String())
	}
	response = nil
	if err := json.Unmarshal(rec.Body.Bytes(), &response); err != nil {
		t.Fatal(err)
	}
	if response["github_organization"] != nil && response["github_organization"] != "" {
		t.Fatalf("organization not cleared: %#v", response)
	}
	if response["auto_provision_users"] != false || response["has_client_secret"] != true {
		t.Fatalf("unexpected update: %#v", response)
	}
}

func TestGitHubCustomerProviderRejectsUnknownOrganisation(t *testing.T) {
	tdb := testutils.CreateTestDB(t, true)
	defer tdb.Close()
	h := NewSSOHandler(tdb.Database, nil, nil, nil, nil, "test-secret", "https://windshift.example.com", "", false, nil, false, nil)
	r := httptest.NewRequest(http.MethodPost, "/api/sso/providers", strings.NewReader(`{"slug":"customers","name":"Customers","provider_type":"github","account_type":"customer","client_id":"client","client_secret":"secret","customer_organisation_id":999999}`))
	w := httptest.NewRecorder()
	h.CreateProvider(w, r)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("customer provider with unknown organisation: status=%d body=%s", w.Code, w.Body.String())
	}
	var response map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &response); err != nil {
		t.Fatal(err)
	}
	if response["error"] != "Customer organisation does not exist" || response["code"] != "VALIDATION_FAILED" {
		t.Fatalf("denial=%v", response)
	}
}

func TestCustomerProviderCannotUseBackendLoginCompletion(t *testing.T) {
	h := &SSOHandler{}
	w := httptest.NewRecorder()
	r := httptest.NewRequest(http.MethodGet, "/api/sso/callback/customer", nil)
	h.completeSSOLogin(w, r, &sso.SSOProvider{AccountType: "customer"}, &sso.OIDCClaims{Subject: "42", Email: "customer@example.com"}, "/", false)
	if w.Code != http.StatusForbidden {
		t.Fatalf("status=%d body=%s", w.Code, w.Body.String())
	}
	var response struct {
		Code string `json:"code"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &response); err != nil {
		t.Fatal(err)
	}
	if response.Code != "INSUFFICIENT_PERMISSION" {
		t.Fatalf("denial=%+v", response)
	}
	if len(w.Result().Cookies()) != 0 {
		t.Fatal("customer provider issued a backend cookie")
	}
}

func TestGitHubProviderAccountModeCannotBeChanged(t *testing.T) {
	tdb := testutils.CreateTestDB(t, true)
	defer tdb.Close()
	h := NewSSOHandler(tdb.Database, nil, nil, nil, nil, "test-secret", "https://windshift.example.com", "", false, nil, false, nil)
	p := &sso.SSOProvider{Slug: "github", Name: "GitHub", ProviderType: sso.ProviderTypeGitHub}
	if err := h.providerStore.Create(p); err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest(http.MethodPut, "/api/sso/providers/1", strings.NewReader(`{"account_type":"customer","customer_organisation_id":9}`))
	r.SetPathValue("id", fmt.Sprint(p.ID))
	w := httptest.NewRecorder()
	h.UpdateProvider(w, r)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("status=%d body=%s", w.Code, w.Body.String())
	}
	var response struct{ Error, Code string }
	if err := json.Unmarshal(w.Body.Bytes(), &response); err != nil {
		t.Fatal(err)
	}
	if response.Code != "VALIDATION_FAILED" || response.Error != "Account type and customer organisation cannot be changed; create a new provider" {
		t.Fatalf("denial=%+v", response)
	}
	stored, err := h.providerStore.GetByID(p.ID)
	if err != nil {
		t.Fatal(err)
	}
	if stored.AccountType != "internal" || stored.CustomerOrganisationID != nil {
		t.Fatalf("provider mutated: %+v", stored)
	}
}

func TestGitHubCallbackLogsSafeDiagnosticsAndDistinguishesUnavailableMembership(t *testing.T) {
	for _, tc := range []struct {
		name        string
		status      int
		wantMessage string
	}{
		{"membership not found", http.StatusNotFound, "Access requires active membership in the configured GitHub organization"},
		{"application approval required", http.StatusForbidden, "GitHub organization membership could not be checked. Please try again or ask your administrator to check GitHub application access."},
		{"rate limited", http.StatusTooManyRequests, "GitHub organization membership could not be checked. Please try again or ask your administrator to check GitHub application access."},
		{"provider unavailable", http.StatusServiceUnavailable, "GitHub organization membership could not be checked. Please try again or ask your administrator to check GitHub application access."},
		{"token response contains credentials", 0, "GitHub authentication failed. Please try signing in again."},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tdb := testutils.CreateTestDB(t, true)
			defer tdb.Close()
			h := NewSSOHandler(tdb.Database, nil, nil, nil, nil, "test-secret", "https://windshift.example.com", "", false, nil, false, nil)
			secret, err := h.encryption.Encrypt("sensitive-client-secret")
			if err != nil {
				t.Fatal(err)
			}
			p := &sso.SSOProvider{Slug: "github", Name: "GitHub", ProviderType: sso.ProviderTypeGitHub, Enabled: true, AutoProvisionUsers: true, GitHubOrganization: "Windshiftapp", ClientSecretEncrypted: secret}
			if err := h.providerStore.Create(p); err != nil {
				t.Fatal(err)
			}
			if err := repository.NewSSOStateRepository(tdb.Database).StoreOIDC(p.ID, "state", "sensitive-pkce-verifier", "/", false, time.Now().Add(time.Hour)); err != nil {
				t.Fatal(err)
			}
			h.githubService = githubTestAuthenticator(func(context.Context, *sso.SSOProvider, string, string, string, string) (*sso.OIDCClaims, error) {
				if tc.status == 0 {
					return nil, fmt.Errorf("token exchange returned sensitive-access-token sensitive-client-secret sensitive-pkce-verifier sensitive-authorization-code")
				}
				category := sso.ErrGitHubOrganizationUnavailable
				if tc.status == http.StatusNotFound {
					category = sso.ErrGitHubOrganization
				}
				return nil, fmt.Errorf("%w: %w", category, &sso.GitHubAPIError{Operation: "membership", StatusCode: tc.status})
			})
			var log bytes.Buffer
			previous := slog.Default()
			slog.SetDefault(slog.New(slog.NewJSONHandler(&log, nil)))
			t.Cleanup(func() { slog.SetDefault(previous) })
			r := httptest.NewRequest(http.MethodGet, "/api/sso/callback/github?state=state&code=sensitive-authorization-code", nil)
			r.SetPathValue("slug", "github")
			r.AddCookie(&http.Cookie{Name: h.githubStateCookie(r, p).Name, Value: "state"})
			w := httptest.NewRecorder()
			h.Callback(w, r)
			assertGitHubLoginError(t, w, tc.wantMessage)
			var record struct {
				Level, Msg, Component, Provider, Operation string
				StatusCode                                 int `json:"status_code"`
			}
			if err := json.Unmarshal(log.Bytes(), &record); err != nil {
				t.Fatal(err)
			}
			if record.Level != "WARN" || record.Msg != "GitHub sign-in failed" || record.Component != "sso" || record.Provider != "github" {
				t.Fatalf("log=%s", log.String())
			}
			if tc.status != 0 && (record.Operation != "membership" || record.StatusCode != tc.status) {
				t.Fatalf("missing API diagnostics: %s", log.String())
			}
			if tc.status == 0 && (record.Operation != "" || record.StatusCode != 0) {
				t.Fatalf("unexpected token error details: %s", log.String())
			}
			if strings.Contains(log.String(), "sensitive-") || strings.Contains(w.Header().Get("Location"), "sensitive-") {
				t.Fatal("credentials exposed in logs or redirect")
			}
			var sessions, accounts int
			if err := tdb.Database.QueryRow("SELECT COUNT(*) FROM user_sessions").Scan(&sessions); err != nil {
				t.Fatal(err)
			}
			if err := tdb.Database.QueryRow("SELECT COUNT(*) FROM user_external_accounts").Scan(&accounts); err != nil {
				t.Fatal(err)
			}
			if sessions != 0 || accounts != 0 {
				t.Fatalf("failed login created sessions=%d accounts=%d", sessions, accounts)
			}
		})
	}
}

type githubTestAuthenticator func(context.Context, *sso.SSOProvider, string, string, string, string) (*sso.OIDCClaims, error)

func (f githubTestAuthenticator) Authenticate(ctx context.Context, p *sso.SSOProvider, secret, redirect, code, verifier string) (*sso.OIDCClaims, error) {
	return f(ctx, p, secret, redirect, code, verifier)
}

func TestGitHubLoginStateAndPKCE(t *testing.T) {
	for _, tc := range []struct{ redirect, want string }{
		{"/items?view=board", "/items?view=board"},
		{"https://attacker.example/steal", "/"},
		{"//attacker.example/steal", "/"},
		{"windshift://oauth/callback", "windshift://oauth/callback"},
	} {
		t.Run(tc.redirect, func(t *testing.T) {
			tdb := testutils.CreateTestDB(t, true)
			defer tdb.Close()
			h := NewSSOHandler(tdb.Database, nil, nil, nil, nil, "test-secret", "https://windshift.example.com", "", false, nil, false, nil)
			p := &sso.SSOProvider{Slug: "github", Name: "GitHub", ProviderType: sso.ProviderTypeGitHub, Enabled: true, ClientID: "client", GitHubOrganization: "Windshiftapp"}
			if err := h.providerStore.Create(p); err != nil {
				t.Fatal(err)
			}
			r := httptest.NewRequest(http.MethodGet, "/api/sso/login/github?remember_me=true&redirect_uri="+url.QueryEscape(tc.redirect), nil)
			r.SetPathValue("slug", "github")
			w := httptest.NewRecorder()
			h.StartLogin(w, r)
			if w.Code != http.StatusFound {
				t.Fatalf("status = %d: %s", w.Code, w.Body.String())
			}
			target, err := url.Parse(w.Header().Get("Location"))
			if err != nil {
				t.Fatal(err)
			}
			q := target.Query()
			if target.Scheme != "https" || target.Host != "github.com" || target.Path != "/login/oauth/authorize" {
				t.Fatalf("authorize URL = %s", target)
			}
			if q.Get("scope") != "read:user user:email read:org" || q.Get("code_challenge_method") != "S256" || q.Get("client_id") != "client" || q.Get("redirect_uri") != "https://windshift.example.com/api/sso/callback/github" {
				t.Fatalf("authorize params = %v", q)
			}
			stored, err := repository.NewSSOStateRepository(tdb.Database).GetValid(q.Get("state"), p.ID, time.Now())
			if err != nil {
				t.Fatal(err)
			}
			if !stored.RememberMe || stored.RedirectURI != tc.want || stored.Nonce == "" {
				t.Fatalf("stored state = %#v", stored)
			}
			challenge := oauth2.S256ChallengeOption(stored.Nonce)
			wantURL := sso.GitHubOAuthConfig(p, "", "https://windshift.example.com/api/sso/callback/github").AuthCodeURL(q.Get("state"), challenge)
			if target.String() != wantURL {
				t.Fatalf("PKCE URL = %s, want %s", target, wantURL)
			}
			cookies := w.Result().Cookies()
			if len(cookies) != 1 || cookies[0].Value != q.Get("state") || cookies[0].Name != "__Host-windshift-github-state-1" || !cookies[0].Secure || !cookies[0].HttpOnly || cookies[0].Path != "/" || cookies[0].SameSite != http.SameSiteLaxMode || cookies[0].MaxAge != 900 {
				t.Fatalf("state cookie = %#v", cookies)
			}
		})
	}
}

func TestGitHubCallbackRejectsUnboundExpiredAndReplayedState(t *testing.T) {
	for _, tc := range []struct {
		name, state, cookie    string
		expired, wrongProvider bool
	}{
		{"missing state", "", "", false, false},
		{"missing browser binding", "state", "", false, false},
		{"wrong browser", "state", "other", false, false},
		{"expired state", "state", "state", true, false},
		{"wrong provider", "state", "state", false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tdb := testutils.CreateTestDB(t, true)
			defer tdb.Close()
			h := NewSSOHandler(tdb.Database, nil, nil, nil, nil, "test-secret", "https://windshift.example.com", "", false, nil, false, nil)
			p := &sso.SSOProvider{Slug: "github", Name: "GitHub", ProviderType: sso.ProviderTypeGitHub, Enabled: true}
			if err := h.providerStore.Create(p); err != nil {
				t.Fatal(err)
			}
			storedProvider := p.ID
			if tc.wrongProvider {
				other := &sso.SSOProvider{Slug: "other", Name: "Other", ProviderType: sso.ProviderTypeGitHub}
				if err := h.providerStore.Create(other); err != nil {
					t.Fatal(err)
				}
				storedProvider = other.ID
			}
			expiry := time.Now().Add(time.Hour)
			if tc.expired {
				expiry = time.Now().Add(-time.Hour)
			}
			if err := repository.NewSSOStateRepository(tdb.Database).StoreOIDC(storedProvider, "state", "verifier", "/", false, expiry); err != nil {
				t.Fatal(err)
			}
			h.githubService = githubTestAuthenticator(func(context.Context, *sso.SSOProvider, string, string, string, string) (*sso.OIDCClaims, error) {
				t.Fatal("invalid state reached GitHub")
				return nil, nil
			})
			r := httptest.NewRequest(http.MethodGet, "/api/sso/callback/github?code=code&state="+tc.state, nil)
			r.SetPathValue("slug", "github")
			if tc.cookie != "" {
				r.AddCookie(&http.Cookie{Name: h.githubStateCookie(r, p).Name, Value: tc.cookie})
			}
			w := httptest.NewRecorder()
			h.Callback(w, r)
			assertGitHubLoginError(t, w, "Login session expired. Please try signing in again.")
		})
	}
}

func TestGitHubCallbackAccountAndSessionContracts(t *testing.T) {
	for _, tc := range []struct {
		name                             string
		signup, existing, linked, denied bool
		wantError                        string
	}{
		{name: "signup allowed", signup: true},
		{name: "signup disabled", wantError: "User account not found. Contact your administrator."},
		{name: "existing account linked by verified email", existing: true},
		{name: "stable GitHub ID survives username and email change", existing: true, linked: true},
		{name: "organization denial blocks an already linked account", existing: true, linked: true, denied: true, wantError: "Access requires active membership in the configured GitHub organization"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tdb := testutils.CreateTestDB(t, true)
			defer tdb.Close()
			manager := auth.NewSessionManagerWithValidationCacheTTL(tdb.Database, true, false, nil, "test-session-secret", "off", 0)
			h := NewSSOHandler(tdb.Database, manager, nil, nil, nil, "test-secret", "https://windshift.example.com", "", false, utils.NewIPExtractor(false, nil), false, nil)
			secret, err := h.encryption.Encrypt("secret")
			if err != nil {
				t.Fatal(err)
			}
			p := &sso.SSOProvider{Slug: "github", Name: "GitHub", ProviderType: sso.ProviderTypeGitHub, Enabled: true, AutoProvisionUsers: tc.signup, ClientSecretEncrypted: secret, GitHubOrganization: "Windshiftapp"}
			if err := h.providerStore.Create(p); err != nil {
				t.Fatal(err)
			}
			claims := &sso.OIDCClaims{Subject: "12345", Username: "octocat", Email: "verified@example.com", EmailVerified: true, EmailVerifiedProvided: true}
			var existingID int
			if tc.existing {
				user, err := h.userStore.CreateUser(claims, true)
				if err != nil {
					t.Fatal(err)
				}
				existingID = user.ID
				if tc.linked {
					if err := h.userStore.LinkExternalAccount(user.ID, p.ID, claims.Subject, claims.Email, claims); err != nil {
						t.Fatal(err)
					}
					claims.Username = "renamed"
					claims.Email = "new@example.com"
				}
			}
			calls := 0
			h.githubService = githubTestAuthenticator(func(_ context.Context, provider *sso.SSOProvider, secret, redirect, code, verifier string) (*sso.OIDCClaims, error) {
				calls++
				if provider.GitHubOrganization != "Windshiftapp" || secret != "secret" || redirect != "https://windshift.example.com/api/sso/callback/github" || code != "code" || verifier != "verifier" {
					t.Fatalf("wrong authentication parameters: %#v %s %s %s", provider, redirect, code, verifier)
				}
				if tc.denied {
					return nil, sso.ErrGitHubOrganization
				}
				return claims, nil
			})
			if err := repository.NewSSOStateRepository(tdb.Database).StoreOIDC(p.ID, "state", "verifier", "/items?view=board", true, time.Now().Add(time.Hour)); err != nil {
				t.Fatal(err)
			}
			callback := func() *httptest.ResponseRecorder {
				r := httptest.NewRequest(http.MethodGet, "/api/sso/callback/github?state=state&code=code", nil)
				r.SetPathValue("slug", "github")
				r.AddCookie(&http.Cookie{Name: h.githubStateCookie(r, p).Name, Value: "state"})
				w := httptest.NewRecorder()
				h.Callback(w, r)
				return w
			}
			w := callback()
			if tc.wantError != "" {
				assertGitHubLoginError(t, w, tc.wantError)
				var sessions int
				if err := tdb.Database.QueryRow("SELECT COUNT(*) FROM user_sessions").Scan(&sessions); err != nil {
					t.Fatal(err)
				}
				if sessions != 0 {
					t.Fatalf("denied sign-in created %d sessions", sessions)
				}
			} else {
				if w.Code != http.StatusFound || w.Header().Get("Location") != "/items?view=board" {
					t.Fatalf("callback = %d %s", w.Code, w.Header().Get("Location"))
				}
				account, err := h.userStore.FindExternalAccount(p.ID, "12345")
				if err != nil {
					t.Fatal(err)
				}
				if tc.existing && account.UserID != existingID {
					t.Fatalf("linked to %d, want %d", account.UserID, existingID)
				}
				var userID int
				var expiresAt time.Time
				if err := tdb.Database.QueryRow("SELECT user_id, expires_at FROM user_sessions").Scan(&userID, &expiresAt); err != nil {
					t.Fatal(err)
				}
				if userID != account.UserID || expiresAt.Before(time.Now().Add(29*24*time.Hour)) {
					t.Fatalf("session user=%d expiry=%v", userID, expiresAt)
				}
				found := false
				for _, cookie := range w.Result().Cookies() {
					if cookie.Name == auth.SessionCookieName {
						found = cookie.HttpOnly && cookie.MaxAge > 0
					}
				}
				if !found {
					t.Fatal("remembered session cookie not issued")
				}
			}
			assertGitHubLoginError(t, callback(), "Login session expired. Please try signing in again.")
			if calls != 1 {
				t.Fatalf("GitHub authentication called %d times, want 1", calls)
			}
		})
	}
}

func assertGitHubLoginError(t *testing.T, w *httptest.ResponseRecorder, want string) {
	t.Helper()
	target, err := url.Parse(w.Header().Get("Location"))
	if err != nil {
		t.Fatal(err)
	}
	if w.Code != http.StatusFound || target.Path != "/" || target.Query().Get("sso_error") != want {
		t.Fatalf("callback status=%d location=%s, want error %q", w.Code, target, want)
	}
	for _, cookie := range w.Result().Cookies() {
		if cookie.Name == auth.SessionCookieName {
			t.Fatal("denied sign-in issued session cookie")
		}
	}
}

func TestGitHubProviderRejectsInvalidOrganizationAndIgnoresUnsafeScopes(t *testing.T) {
	tdb := testutils.CreateTestDB(t, true)
	defer tdb.Close()
	h := NewSSOHandler(tdb.Database, nil, nil, nil, nil, "test-secret", "https://windshift.example.com", "", false, nil, false, nil)
	for _, org := range []string{"https://github.com/Windshiftapp", "../org", "org--name"} {
		payload, _ := json.Marshal(map[string]any{"slug": "github", "name": "GitHub", "provider_type": "github", "client_id": "client", "client_secret": "secret", "github_organization": org})
		r := httptest.NewRequest(http.MethodPost, "/api/sso/providers", strings.NewReader(string(payload)))
		w := httptest.NewRecorder()
		h.CreateProvider(w, r)
		if w.Code != http.StatusBadRequest {
			t.Fatalf("organization %q: status=%d", org, w.Code)
		}
		var got map[string]any
		if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
			t.Fatal(err)
		}
		want := map[string]any{"error": "GitHub organization must be a valid organization login, not a URL", "code": "VALIDATION_FAILED"}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("denial=%v, want %v", got, want)
		}
	}
	r := httptest.NewRequest(http.MethodPost, "/api/sso/providers", strings.NewReader(`{"slug":"github","name":"GitHub","provider_type":"github","client_id":"client","client_secret":"secret","scopes":"repo admin:org","require_verified_email":true,"attribute_mapping":"{\"email\":\"untrusted\"}"}`))
	w := httptest.NewRecorder()
	h.CreateProvider(w, r)
	if w.Code != http.StatusCreated {
		t.Fatalf("create status=%d: %s", w.Code, w.Body.String())
	}
	p, err := h.providerStore.GetBySlug("github")
	if err != nil {
		t.Fatal(err)
	}
	if p.Scopes != "read:user user:email" || p.RequireVerifiedEmail || p.AttributeMapping != "{}" {
		t.Fatalf("unsafe provider settings: %#v", p)
	}
}
