//go:build test

package scm

import (
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/pem"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"windshift/internal/models"
	"windshift/internal/testutils"
)

func TestIssueSyncPreflight(t *testing.T) {
	t.Parallel()
	for _, kind := range []string{"github", "gitea"} {
		t.Run(kind, func(t *testing.T) {
			f := newResumeFixture(t, kind, 0, 0)
			shared, err := f.enc.Encrypt("provider")
			if err != nil {
				t.Fatal(err)
			}
			if _, err := f.db.Exec(`UPDATE scm_providers SET personal_access_token_encrypted=? WHERE id=1`, shared); err != nil {
				t.Fatal(err)
			}
			count := testutils.CountStatements(f.db)
			svc := NewIssueSyncService(count, f.enc)
			base, auth, limit, scopes := "/repos/acme/widget", "Bearer pat", "per_page", "repo"
			if kind == "gitea" {
				base, auth, limit, scopes = "/api/v1"+base, "token pat", "limit", "write:issue, write:repository"
			}
			for _, tc := range []struct {
				name, callback, write, hook, err string
				comments, reverse                bool
			}{
				{"missing repository", "", "", "", "read the repository", false, false},
				{"replaced repository", "", "", "", "no longer matches", false, false},
				{"disabled tracker", "", "", "", "enable the repository issue tracker", false, false},
				{"read denied", "", "", "", "read issues", false, false},
				{"import only", "", "denied", "no_callback", "", false, false},
				{"no comment write", "", "", "", "issue write access", true, false},
				{"no status write", "", "", "", "issue write access", false, true},
				{"loopback", "http://127.0.0.1:8080", "unknown", "no_callback", "", false, false},
				{"hook denied", "https://windshift.test", "unknown", "denied", "", true, true},
				{"scoped", "https://windshift.test", "allowed", "allowed", "", true, true},
			} {
				t.Run(tc.name, func(t *testing.T) {
					svc.SetWebhookBaseURL(tc.callback)
					var calls atomic.Int32
					f.mu.Lock()
					f.intercept = func(w http.ResponseWriter, r *http.Request) bool {
						calls.Add(1)
						if r.Method != "GET" || r.Header.Get("Authorization") != auth {
							t.Errorf("unexpected method or credential on %s", r.URL)
						}
						if r.URL.Path != base && r.URL.Query().Get(limit) != "1" {
							t.Errorf("unbounded probe: %s", r.URL)
						}
						switch r.URL.Path {
						case base:
							switch tc.name {
							case "missing repository":
								http.Error(w, "private response", 404)
							case "replaced repository":
								_, _ = w.Write([]byte(`{"id":99,"full_name":"acme/widget"}`))
							case "disabled tracker":
								_, _ = w.Write([]byte(`{"has_issues":false}`))
							case "import only", "no comment write", "no status write":
								_, _ = w.Write([]byte(`{"permissions":{"push":false,"admin":false}}`))
							default:
								_, _ = w.Write([]byte(`{"permissions":{"push":true,"admin":true}}`))
							}
						case base + "/issues":
							if tc.name == "read denied" {
								http.Error(w, "private response", 403)
								return true
							}
							if tc.name == "scoped" {
								w.Header().Set("X-OAuth-Scopes", scopes)
							}
							_, _ = w.Write([]byte(`[]`))
						case base + "/hooks":
							if tc.name != "hook denied" {
								t.Error("unnecessary hook probe")
							}
							http.Error(w, "private response", 403)
						default:
							t.Errorf("unexpected request: %s", r.URL)
						}
						return true
					}
					f.mu.Unlock()
					req := models.IssueSyncConfigRequest{WorkspaceRepositoryID: 1, SyncComments: tc.comments}
					if tc.reverse {
						req.ReverseStatusMapping = `{"12":"closed"}`
					}
					count.ResetQueries()
					result, err := svc.PreflightIssueSync(t.Context(), 1, req)
					if calls.Load() == 0 || calls.Load() > 3 || len(count.WriteTexts()) != 0 {
						t.Fatalf("requests=%d writes=%v", calls.Load(), count.WriteTexts())
					}
					if tc.err != "" {
						if err == nil || !strings.Contains(err.Error(), tc.err) || strings.Contains(err.Error(), "private response") {
							t.Fatalf("expected %q, got %v", tc.err, err)
						}
					} else if err != nil || !result.IssueRead || result.IssueWrite != tc.write || result.Webhook != tc.hook {
						t.Fatalf("capabilities: %+v, %v", result, err)
					}
				})
			}
		})
	}
}

func TestIssueSyncProviderPATPreflightAndImport(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ kind, auth string }{{"gitea", "token shared"}, {"github", "Bearer shared"}} {
		t.Run(tc.kind, func(t *testing.T) {
			f := newResumeFixture(t, tc.kind, 1, 0)
			shared, err := f.enc.Encrypt("shared")
			if err != nil {
				t.Fatal(err)
			}
			if _, err := f.db.Exec(`UPDATE scm_providers SET personal_access_token_encrypted=? WHERE id=1`, shared); err != nil {
				t.Fatal(err)
			}
			if _, err := f.db.Exec(`UPDATE workspace_scm_connections SET personal_access_token_encrypted=NULL WHERE id=1`); err != nil {
				t.Fatal(err)
			}
			f.intercept = func(w http.ResponseWriter, r *http.Request) bool {
				path := strings.TrimPrefix(r.URL.Path, "/api/v1")
				if strings.HasPrefix(path, "/repos/") && r.Header.Get("Authorization") != tc.auth {
					t.Errorf("missing provider PAT on %s", path)
				}
				switch {
				case path == "/repos/acme/widget":
					_, _ = w.Write([]byte(`{"full_name":"acme/widget"}`))
				case path == "/repos/acme/widget/issues" && !r.URL.Query().Has("page"):
					_, _ = w.Write([]byte(`[]`))
				default:
					return false
				}
				return true
			}
			svc := f.service()
			caps, err := svc.PreflightIssueSync(t.Context(), 1, models.IssueSyncConfigRequest{WorkspaceRepositoryID: 1})
			if err != nil || !caps.IssueRead {
				t.Fatalf("provider PAT preflight: %+v, %v", caps, err)
			}
			if err := svc.TriggerSync(t.Context(), 1); err != nil {
				t.Fatal(err)
			}
			var title string
			if err := f.db.QueryRow(`SELECT i.title FROM items i JOIN issue_sync_items a ON a.item_id=i.id`).Scan(&title); err != nil || title != "Issue 1" {
				t.Fatalf("imported title = %q, %v", title, err)
			}
		})
	}
}

func TestIssueSyncPreflightConnectionBoundary(t *testing.T) {
	t.Parallel()
	f := newResumeFixture(t, "github", 0, 0)
	f.intercept = func(w http.ResponseWriter, r *http.Request) bool {
		t.Errorf("unexpected provider access: %s", r.URL)
		w.WriteHeader(403)
		return true
	}
	svc := f.service()
	for _, tc := range []struct{ query, want string }{
		{`UPDATE scm_providers SET provider_type='gitlab' WHERE id=1`, "GitHub and Forgejo/Gitea"},
		{`UPDATE scm_providers SET provider_type='github', enabled=false WHERE id=1`, "active repository"},
		{`UPDATE scm_providers SET enabled=true, personal_access_token_encrypted=NULL WHERE id=1`, "workspace token"},
	} {
		if _, err := f.db.Exec(tc.query); err != nil {
			t.Fatal(err)
		}
		if tc.want == "workspace token" {
			if _, err := f.db.Exec(`UPDATE workspace_scm_connections SET personal_access_token_encrypted=NULL WHERE id=1`); err != nil {
				t.Fatal(err)
			}
		}
		_, err := svc.PreflightIssueSync(t.Context(), 1, models.IssueSyncConfigRequest{WorkspaceRepositoryID: 1})
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Fatalf("want %q, got %v", tc.want, err)
		}
	}
}

func TestIssueSyncGitHubAppPreflight(t *testing.T) {
	t.Parallel()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	for _, permission := range []string{"none", "read", "write"} {
		t.Run(permission, func(t *testing.T) {
			var tokens atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method == "POST" && r.URL.Path == "/app/installations/71/access_tokens" {
					tokens.Add(1)
					if !strings.HasPrefix(r.Header.Get("Authorization"), "Bearer ey") {
						t.Error("missing app JWT")
					}
					w.WriteHeader(201)
					_, _ = fmt.Fprintf(w, `{"token":"installation","expires_at":"2099-01-01T00:00:00Z","permissions":{"issues":%q,"repository_hooks":"write"}}`, permission)
					return
				}
				if r.Method != "GET" || r.Header.Get("Authorization") != "Bearer installation" {
					t.Errorf("unexpected request %s %s", r.Method, r.URL)
				}
				switch r.URL.Path {
				case "/repos/acme/widget":
					_, _ = w.Write([]byte(`{"full_name":"acme/widget"}`))
				case "/repos/acme/widget/issues":
					_, _ = w.Write([]byte(`[]`))
				default:
					t.Errorf("unexpected path: %s", r.URL)
				}
			}))
			defer server.Close()
			p, err := NewGitHubProvider(ProviderConfig{
				BaseURL: server.URL, AuthMethod: models.SCMAuthMethodGitHubApp, GitHubAppID: "31", GitHubAppInstallationID: "71",
				GitHubAppPrivateKey: string(pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(key)})),
			})
			if err != nil {
				t.Fatal(err)
			}
			result, err := p.issueAccess(t.Context(), issueSyncTarget{name: "acme/widget"}, true)
			if tokens.Load() != 1 {
				t.Fatalf("installation tokens requested: %d", tokens.Load())
			}
			if permission == "none" {
				if err == nil || !strings.Contains(err.Error(), "read issues") {
					t.Fatal(err)
				}
				return
			}
			want := AccessDenied
			if permission == "write" {
				want = AccessAllowed
			}
			if err != nil || result.IssueWrite != want || result.Webhook != AccessAllowed {
				t.Fatalf("app grants: %+v %v", result, err)
			}
		})
	}
}
