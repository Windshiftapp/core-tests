//go:build test

package sso

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"reflect"
	"strings"
	"testing"

	"golang.org/x/oauth2"
)

type githubRoundTripper func(*http.Request) (*http.Response, error)

func (f githubRoundTripper) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestGitHubAuthenticateVerifiedIdentityAndPKCE(t *testing.T) {
	for _, organization := range []string{"", "Windshiftapp"} {
		t.Run("organization="+organization, func(t *testing.T) {
			var paths []string
			service := NewGitHubService()
			service.client.Transport = githubRoundTripper(func(r *http.Request) (*http.Response, error) {
				paths = append(paths, r.URL.Host+r.URL.Path)
				body := ""
				if r.URL.Host == "github.com" {
					if r.Method != http.MethodPost || r.URL.Path != "/login/oauth/access_token" {
						t.Fatalf("unexpected token request: %s %s", r.Method, r.URL)
					}
					if err := r.ParseForm(); err != nil {
						t.Fatal(err)
					}
					for key, want := range map[string]string{"code": "authorization-code", "code_verifier": "pkce-verifier", "client_id": "client", "client_secret": "secret", "redirect_uri": "https://windshift.example.com/api/sso/callback/github"} {
						if got := r.Form.Get(key); got != want {
							t.Errorf("%s = %q, want %q", key, got, want)
						}
					}
					body = `{"access_token":"github-token","token_type":"bearer"}`
				} else {
					if r.URL.Host != "api.github.com" || r.Header.Get("Authorization") != "Bearer github-token" {
						t.Fatalf("unexpected API request: %s", r.URL)
					}
					switch r.URL.Path {
					case "/user":
						body = `{"id":12345,"login":"octocat","name":"Octo Cat","avatar_url":"https://avatars.githubusercontent.com/u/12345","email":"untrusted@example.com"}`
					case "/user/emails":
						body = `[{"email":"unverified@example.com","verified":false,"primary":true},{"email":"secondary@example.com","verified":true},{"email":"verified@example.com","verified":true,"primary":true}]`
					case "/user/memberships/orgs/Windshiftapp":
						body = `{"state":"active","organization":{"login":"windshiftapp"}}`
					default:
						t.Fatalf("unexpected API path: %s", r.URL)
					}
				}
				return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": []string{"application/json"}}, Body: io.NopCloser(strings.NewReader(body))}, nil
			})
			provider := &SSOProvider{ClientID: "client", GitHubOrganization: organization}
			claims, err := service.Authenticate(context.Background(), provider, "secret", "https://windshift.example.com/api/sso/callback/github", "authorization-code", "pkce-verifier")
			if err != nil {
				t.Fatal(err)
			}
			want := &OIDCClaims{Subject: "12345", Username: "octocat", Name: "Octo Cat", Picture: "https://avatars.githubusercontent.com/u/12345", Email: "verified@example.com", EmailVerified: true, EmailVerifiedProvided: true}
			if !reflect.DeepEqual(claims, want) {
				t.Fatalf("claims = %#v, want %#v", claims, want)
			}
			wantPaths := []string{"github.com/login/oauth/access_token", "api.github.com/user"}
			if organization != "" {
				wantPaths = append(wantPaths, "api.github.com/user/memberships/orgs/Windshiftapp")
			}
			wantPaths = append(wantPaths, "api.github.com/user/emails")
			if !reflect.DeepEqual(paths, wantPaths) {
				t.Fatalf("paths = %v, want %v", paths, wantPaths)
			}
		})
	}
}

func TestGitHubOrganizationFailuresRetainDiagnostics(t *testing.T) {
	for _, status := range []int{http.StatusForbidden, http.StatusTooManyRequests, http.StatusServiceUnavailable} {
		t.Run(http.StatusText(status), func(t *testing.T) {
			service := NewGitHubService()
			service.client.Transport = githubRoundTripper(func(r *http.Request) (*http.Response, error) {
				body, responseStatus := `{"id":12345,"login":"octocat"}`, http.StatusOK
				if r.URL.Path != "/user" {
					body, responseStatus = `{"message":"sensitive-response-body"}`, status
				}
				return &http.Response{StatusCode: responseStatus, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body))}, nil
			})
			claims, err := service.fetchIdentity(context.Background(), "sensitive-access-token", "Windshiftapp")
			if claims != nil || err == nil {
				t.Fatalf("claims=%#v error=%v, want denied login", claims, err)
			}
			if errors.Is(err, ErrGitHubOrganization) {
				t.Fatalf("API failure misreported as nonmembership: %v", err)
			}
			if !errors.Is(err, ErrGitHubOrganizationUnavailable) {
				t.Fatalf("error=%v, want organization verification unavailable", err)
			}
			var apiError *GitHubAPIError
			if !errors.As(err, &apiError) || apiError.Operation != "membership" || apiError.StatusCode != status {
				t.Fatalf("incorrect API diagnostics: %#v", apiError)
			}
			if !strings.Contains(err.Error(), fmt.Sprint(status)) || !strings.Contains(err.Error(), "membership") {
				t.Fatalf("missing operation/status diagnostics: %v", err)
			}
			if strings.Contains(err.Error(), "sensitive-") {
				t.Fatalf("error exposes credentials or response: %v", err)
			}
		})
	}
}

func TestGitHubOrganizationTransportFailurePreservesCause(t *testing.T) {
	service := NewGitHubService()
	cause := errors.New("sensitive-transport-details")
	service.client.Transport = githubRoundTripper(func(r *http.Request) (*http.Response, error) {
		if r.URL.Path != "/user" {
			return nil, cause
		}
		return &http.Response{StatusCode: http.StatusOK, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(`{"id":12345,"login":"octocat"}`))}, nil
	})
	claims, err := service.fetchIdentity(context.Background(), "sensitive-access-token", "Windshiftapp")
	if claims != nil || !errors.Is(err, cause) {
		t.Fatalf("claims=%#v error=%v, want preserved cause", claims, err)
	}
	if !errors.Is(err, ErrGitHubOrganizationUnavailable) {
		t.Fatalf("error=%v, want organization verification unavailable", err)
	}
	if errors.Is(err, ErrGitHubOrganization) || strings.Contains(err.Error(), "sensitive-") {
		t.Fatalf("unsafe or misleading error: %v", err)
	}
}

func TestGitHubIdentityFailsClosed(t *testing.T) {
	cases := []struct {
		name, organization, membership, emails string
		status                                 int
		want                                   error
	}{
		{"unverified email", "", "", `[{"email":"unverified@example.com","verified":false,"primary":true}]`, 200, ErrGitHubVerifiedEmail},
		{"missing email", "", "", `[]`, 200, ErrGitHubVerifiedEmail},
		{"pending membership", "Windshiftapp", `{"state":"pending","organization":{"login":"Windshiftapp"}}`, "", 200, ErrGitHubOrganization},
		{"wrong organization", "Windshiftapp", `{"state":"active","organization":{"login":"other"}}`, "", 200, ErrGitHubOrganization},
		{"not a member", "Windshiftapp", `{}`, "", 404, ErrGitHubOrganization},
		{"organization approval required", "Windshiftapp", `{}`, "", 403, ErrGitHubOrganizationUnavailable},
		{"rate limited", "Windshiftapp", `{}`, "", 429, ErrGitHubOrganizationUnavailable},
		{"GitHub unavailable", "Windshiftapp", `{}`, "", 503, ErrGitHubOrganizationUnavailable},
		{"malformed membership", "Windshiftapp", `broken`, "", 200, ErrGitHubOrganizationUnavailable},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			service := NewGitHubService()
			service.client.Transport = githubRoundTripper(func(r *http.Request) (*http.Response, error) {
				body, status := `{"id":12345,"login":"octocat","email":"untrusted@example.com"}`, 200
				switch r.URL.Path {
				case "/user":
				case "/user/emails":
					if tc.organization != "" {
						t.Fatal("emails fetched before membership was verified")
					}
					body = tc.emails
				default:
					body, status = tc.membership, tc.status
				}
				return &http.Response{StatusCode: status, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body))}, nil
			})
			claims, err := service.fetchIdentity(context.Background(), "token", tc.organization)
			if !errors.Is(err, tc.want) || claims != nil {
				t.Fatalf("claims = %#v, error = %v, want %v", claims, err, tc.want)
			}
		})
	}
}

func TestGitHubOAuthScopesAndOrganizationValidation(t *testing.T) {
	for _, tc := range []struct {
		org  string
		want []string
	}{
		{"", []string{"read:user", "user:email"}},
		{"Windshiftapp", []string{"read:user", "user:email", "read:org"}},
	} {
		config := GitHubOAuthConfig(&SSOProvider{GitHubOrganization: tc.org}, "", "https://windshift.example.com/callback")
		if !reflect.DeepEqual(config.Scopes, tc.want) {
			t.Errorf("scopes = %v, want %v", config.Scopes, tc.want)
		}
		if config.Endpoint.AuthStyle != oauth2.AuthStyleInParams {
			t.Error("GitHub requires credentials in token request parameters")
		}
	}
	for _, org := range []string{"", "a", "Windshiftapp", "valid-org", strings.Repeat("a", 39)} {
		if !ValidateGitHubOrganization(org) {
			t.Errorf("rejected valid organization %q", org)
		}
	}
	for _, org := range []string{"https://github.com/org", "../org", "org/other", "-org", "org-", "org--other", "org_name", strings.Repeat("a", 40)} {
		if ValidateGitHubOrganization(org) {
			t.Errorf("accepted invalid organization %q", org)
		}
	}
}
