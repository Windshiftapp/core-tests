//go:build test

package wscli

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/BurntSushi/toml"
)

// browserStub replaces the browser launcher for the consent flow: instead of
// opening a browser it plays the consent page's redirect, delivering the
// one-time code to the CLI's loopback callback, and records the authorize URLs
// the CLI produced.
type browserStub struct {
	authorizeURLs []string
}

func stubBrowser(t *testing.T) *browserStub {
	t.Helper()

	stub := &browserStub{}
	previous := openBrowser
	openBrowser = func(rawURL string) error {
		parsed, err := url.Parse(rawURL)
		if err != nil {
			t.Fatalf("parse authorize URL %q: %v", rawURL, err)
		}
		query := parsed.Query()
		callback, err := url.Parse(query.Get("callback"))
		if err != nil || callback.Host == "" {
			t.Fatalf("authorize URL has no usable callback (%q): %v", query.Get("callback"), err)
		}

		callbackQuery := callback.Query()
		callbackQuery.Set("code", "one-time-code")
		callbackQuery.Set("state", query.Get("state"))
		callbackQuery.Set("result", "ok")
		callback.RawQuery = callbackQuery.Encode()

		resp, err := http.Get(callback.String()) //nolint:noctx // loopback test callback
		if err != nil {
			t.Fatalf("deliver browser callback: %v", err)
		}
		_ = resp.Body.Close()

		stub.authorizeURLs = append(stub.authorizeURLs, rawURL)
		return nil
	}
	t.Cleanup(func() { openBrowser = previous })
	return stub
}

// only returns the query of the single authorize URL the flow produced.
func (b *browserStub) only(t *testing.T) url.Values {
	t.Helper()
	if len(b.authorizeURLs) != 1 {
		t.Fatalf("browser opened %d authorize URLs, want 1: %v", len(b.authorizeURLs), b.authorizeURLs)
	}
	parsed, err := url.Parse(b.authorizeURLs[0])
	if err != nil {
		t.Fatalf("parse authorize URL: %v", err)
	}
	return parsed.Query()
}

// fakeCLIAuthServer stands in for the onboarding endpoints of a Windshift
// instance: capabilities, code exchange, and the post-init /users/me probe.
type fakeCLIAuthServer struct {
	server    *httptest.Server
	agentName string

	mu       sync.Mutex
	issued   []string
	capsHits int
}

func newFakeCLIAuthServer(t *testing.T, agentName string) *fakeCLIAuthServer {
	t.Helper()

	f := &fakeCLIAuthServer{agentName: agentName}
	mux := http.NewServeMux()

	mux.HandleFunc("/api/cli/capabilities", func(w http.ResponseWriter, _ *http.Request) {
		f.mu.Lock()
		f.capsHits++
		f.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"auto_onboarding_enabled":true,"manual_tokens_enabled":true,"agents_enabled":true,"token_policy":"all_users"}`))
	})

	mux.HandleFunc("/api/cli/auth/exchange", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Code  string `json:"code"`
			State string `json:"state"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.Code == "" || body.State == "" {
			http.Error(w, "code and state are required", http.StatusBadRequest)
			return
		}

		f.mu.Lock()
		token := fmt.Sprintf("crw_refreshed_%d", len(f.issued)+1)
		f.issued = append(f.issued, token)
		f.mu.Unlock()

		w.Header().Set("Content-Type", "application/json")
		_, _ = fmt.Fprintf(w, `{"token":%q,"agent":{"id":7,"username":%q},"scopes":["users:read"],"hostname":"testhost"}`, token, f.agentName)
	})

	mux.HandleFunc("/rest/api/v2/users/me", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"data":{"id":7,"full_name":"Test Agent","email":"agent@test.local"}}`))
	})

	// Workspace context for the project-tier tail of `ws init`.
	mux.HandleFunc("/rest/api/v2/workspaces", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"data":[{"id":1,"key":"PROJ","name":"Project"}],"pagination":{"page":1,"page_size":50,"total_items":1,"total_pages":1}}`))
	})
	mux.HandleFunc("/rest/api/v2/workspaces/1", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"data":{"id":1,"key":"PROJ","name":"Project"}}`))
	})
	mux.HandleFunc("/rest/api/v2/workspaces/1/statuses", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"data":[{"id":1,"name":"Open","is_default":true,"category":{"id":1,"name":"To Do","is_completed":false}}]}`))
	})
	mux.HandleFunc("/rest/api/v2/workspaces/1/item-types", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"data":[]}`))
	})
	mux.HandleFunc("/rest/api/v2/workspaces/1/workflows", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"data":[]}`))
	})

	f.server = httptest.NewServer(mux)
	t.Cleanup(f.server.Close)
	return f
}

func (f *fakeCLIAuthServer) lastToken(t *testing.T) string {
	t.Helper()
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.issued) == 0 {
		t.Fatal("CLI never exchanged an auth code for a token")
	}
	return f.issued[len(f.issued)-1]
}

func (f *fakeCLIAuthServer) capabilityProbes() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.capsHits
}

func writeTestFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatalf("create %s: %v", filepath.Dir(path), err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
}

func decodeTOMLFile(t *testing.T, path string) Config {
	t.Helper()
	var fileCfg Config
	if _, err := toml.DecodeFile(path, &fileCfg); err != nil {
		t.Fatalf("decode %s: %v", path, err)
	}
	return fileCfg
}

// `ws init help` must print help. Before the fix cobra treated the trailing
// word as a positional argument, so the command actually ran — and on a
// misconfigured instance failed instead of explaining the flags.
func TestInitHelpSubcommandPrintsHelp(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Chdir(t.TempDir())

	var out, errOut bytes.Buffer
	code := Run(context.Background(), []string{"init", "help"}, nil, &out, &errOut, nil)
	if code != 0 {
		t.Fatalf("ws init help exited %d: %s", code, errOut.String())
	}
	for _, want := range []string{"--refresh", "Token refresh:", "ws init --refresh"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("help output missing %q:\n%s", want, out.String())
		}
	}
}

func TestInitRejectsUnknownArguments(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Chdir(t.TempDir())

	var out, errOut bytes.Buffer
	code := Run(context.Background(), []string{"init", "bogus"}, nil, &out, &errOut, nil)
	if code == 0 {
		t.Fatalf("ws init bogus succeeded, stdout:\n%s", out.String())
	}
	if !strings.Contains(errOut.String(), `unknown command "bogus"`) {
		t.Fatalf("error does not name the bad argument:\n%s", errOut.String())
	}
}

// A configured instance must not short-circuit `ws init --refresh`: the whole
// point is re-minting the token, on the same agent, and replacing the stored
// credential without disturbing the rest of the global config.
func TestInitRefreshReplacesGlobalToken(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Chdir(t.TempDir())

	fake := newFakeCLIAuthServer(t, "ws-cli-testhost")
	globalPath := filepath.Join(home, ".config", "ws", "config.toml")
	writeTestFile(t, globalPath, `[server]
  url = "https://previous.example.com"
  token = "crw_old_machine_token"

[defaults]
  workspace_key = "OLD"

[status_aliases]
  done = "3"
`)

	previousTTY := stdinIsTTY
	stdinIsTTY = func() bool { return true }
	t.Cleanup(func() { stdinIsTTY = previousTTY })

	browser := stubBrowser(t)

	var out, errOut bytes.Buffer
	code := Run(context.Background(), []string{"init", "--refresh"}, nil, &out, &errOut, map[string]string{
		"WS_URL":       fake.server.URL,
		"WS_TOKEN":     "",
		"WS_WORKSPACE": "",
	})
	if code != 0 {
		t.Fatalf("ws init --refresh exited %d: %s", code, errOut.String())
	}

	query := browser.only(t)
	if got := query.Get("refresh"); got != "1" {
		t.Errorf("authorize URL refresh = %q, want 1", got)
	}
	if got, want := query.Get("agent_name"), defaultGlobalAgentName(); got != want {
		t.Errorf("authorize URL agent_name = %q, want the existing %q", got, want)
	}

	saved := decodeTOMLFile(t, globalPath)
	if saved.Server.Token != fake.lastToken(t) {
		t.Errorf("server.token = %q, want %q", saved.Server.Token, fake.lastToken(t))
	}
	if saved.Server.URL != fake.server.URL {
		t.Errorf("server.url = %q, want %q", saved.Server.URL, fake.server.URL)
	}
	if saved.Server.AgentName != "ws-cli-testhost" {
		t.Errorf("server.agent_name = %q, want ws-cli-testhost", saved.Server.AgentName)
	}
	if saved.Defaults.WorkspaceKey != "OLD" {
		t.Errorf("defaults.workspace_key = %q, refresh must preserve it", saved.Defaults.WorkspaceKey)
	}
	if saved.StatusAliases["done"] != "3" {
		t.Errorf("status alias done = %q, refresh must preserve it", saved.StatusAliases["done"])
	}
	if !strings.Contains(out.String(), "Refreshed the global CLI token.") {
		t.Errorf("output does not report the refresh:\n%s", out.String())
	}
}

// Without --refresh an already-connected CLI stays put and makes no network
// call to mint another token.
func TestInitWithoutRefreshKeepsConfiguredToken(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Chdir(t.TempDir())

	fake := newFakeCLIAuthServer(t, "ws-cli-testhost")
	globalPath := filepath.Join(home, ".config", "ws", "config.toml")
	writeTestFile(t, globalPath, `[server]
  url = "https://previous.example.com"
  token = "crw_old_machine_token"
  agent_name = "ws-cli-testhost"
`)

	var out, errOut bytes.Buffer
	code := Run(context.Background(), []string{"init", "--global"}, nil, &out, &errOut, map[string]string{
		"WS_URL":   fake.server.URL,
		"WS_TOKEN": "",
	})
	if code != 0 {
		t.Fatalf("ws init --global exited %d: %s", code, errOut.String())
	}
	if !strings.Contains(out.String(), "Already connected as ws-cli-testhost") {
		t.Errorf("output does not report the existing agent:\n%s", out.String())
	}
	if probes := fake.capabilityProbes(); probes != 0 {
		t.Errorf("unexpected onboarding probe (%d) without --refresh", probes)
	}
	if saved := decodeTOMLFile(t, globalPath); saved.Server.Token != "crw_old_machine_token" {
		t.Errorf("server.token = %q, want the existing token untouched", saved.Server.Token)
	}
}

// A project token in ws.toml is the credential the directory uses, so a
// refresh rotates that one in place and preserves the project's own settings.
func TestRefreshEffectiveTokenRotatesProjectToken(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	project := t.TempDir()
	t.Chdir(project)

	fake := newFakeCLIAuthServer(t, "ws-cli-host-project")
	projectPath := filepath.Join(project, "ws.toml")
	writeTestFile(t, projectPath, fmt.Sprintf(`[server]
  url = %q
  token = "crw_old_project_token"
  agent_name = "ws-cli-host-project"

[defaults]
  workspace_key = "PROJ"

[status_aliases]
  progress = "2"
`, fake.server.URL))

	previousTTY := stdinIsTTY
	stdinIsTTY = func() bool { return true }
	t.Cleanup(func() { stdinIsTTY = previousTTY })
	stubBrowser(t)

	previousStdout := stdout
	out := &bytes.Buffer{}
	stdout = out
	t.Cleanup(func() {
		stdout = previousStdout
		resetFlagState()
	})

	initConfig()
	if _, _, err := refreshEffectiveToken(bufio.NewReader(strings.NewReader(""))); err != nil {
		t.Fatalf("refreshEffectiveToken: %v", err)
	}

	saved := decodeTOMLFile(t, projectPath)
	if saved.Server.Token != fake.lastToken(t) {
		t.Errorf("project server.token = %q, want %q", saved.Server.Token, fake.lastToken(t))
	}
	if saved.Server.AgentName != "ws-cli-host-project" {
		t.Errorf("project server.agent_name = %q, want ws-cli-host-project", saved.Server.AgentName)
	}
	if saved.Defaults.WorkspaceKey != "PROJ" {
		t.Errorf("project defaults.workspace_key = %q, refresh must preserve it", saved.Defaults.WorkspaceKey)
	}
	if saved.StatusAliases["progress"] != "2" {
		t.Errorf("project status alias progress = %q, refresh must preserve it", saved.StatusAliases["progress"])
	}
	if strings.Contains(out.String(), "global token") {
		t.Errorf("refresh targeted the global layer instead of the project token:\n%s", out.String())
	}
}

// `ws init --refresh` in a directory whose ws.toml owns its token must leave
// the rotated token in the file: the project-setup tail rewrites ws.toml, and
// previously that write dropped the freshly minted credential.
func TestInitRefreshKeepsRotatedProjectToken(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	project := t.TempDir()
	t.Chdir(project)

	fake := newFakeCLIAuthServer(t, "ws-cli-host-project")
	projectPath := filepath.Join(project, "ws.toml")
	writeTestFile(t, projectPath, fmt.Sprintf(`[server]
  url = %q
  token = "crw_old_project_token"
  agent_name = "ws-cli-host-project"

[defaults]
  workspace_key = "PROJ"
`, fake.server.URL))

	previousTTY := stdinIsTTY
	stdinIsTTY = func() bool { return true }
	t.Cleanup(func() { stdinIsTTY = previousTTY })
	stubBrowser(t)

	var out, errOut bytes.Buffer
	code := Run(context.Background(), []string{"init", "--refresh"}, nil, &out, &errOut, map[string]string{
		"WS_URL":       "",
		"WS_TOKEN":     "",
		"WS_WORKSPACE": "",
	})
	if code != 0 {
		t.Fatalf("ws init --refresh exited %d: %s", code, errOut.String())
	}

	saved := decodeTOMLFile(t, projectPath)
	if saved.Server.Token != fake.lastToken(t) {
		t.Errorf("project server.token = %q, want the rotated %q", saved.Server.Token, fake.lastToken(t))
	}
	if saved.Server.AgentName != "ws-cli-host-project" {
		t.Errorf("project server.agent_name = %q, want ws-cli-host-project", saved.Server.AgentName)
	}
	if saved.Defaults.WorkspaceKey != "PROJ" {
		t.Errorf("project defaults.workspace_key = %q, want PROJ", saved.Defaults.WorkspaceKey)
	}
	if saved.StatusAliases["todo"] != "1" {
		t.Errorf("project status aliases = %v, want the generated todo alias", saved.StatusAliases)
	}
	if _, err := os.Stat(filepath.Join(project, "WINDSHIFT.md")); err != nil {
		t.Errorf("WINDSHIFT.md was not regenerated: %v", err)
	}
}

// A tokenless ws.toml (the portable default) means the global token is the
// credential in use; refreshing must rewrite the global config and leave the
// project file alone.
func TestRefreshEffectiveTokenTargetsGlobalLayerForTokenlessProject(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	project := t.TempDir()
	t.Chdir(project)

	fake := newFakeCLIAuthServer(t, "ws-cli-testhost")
	globalPath := filepath.Join(home, ".config", "ws", "config.toml")
	writeTestFile(t, globalPath, fmt.Sprintf(`[server]
  url = %q
  token = "crw_old_global_token"
  agent_name = "ws-cli-testhost"
`, fake.server.URL))
	projectPath := filepath.Join(project, "ws.toml")
	writeTestFile(t, projectPath, `[defaults]
  workspace_key = "PROJ"
`)

	previousTTY := stdinIsTTY
	stdinIsTTY = func() bool { return true }
	t.Cleanup(func() { stdinIsTTY = previousTTY })
	stubBrowser(t)

	previousStdout := stdout
	stdout = &bytes.Buffer{}
	t.Cleanup(func() {
		stdout = previousStdout
		resetFlagState()
	})

	initConfig()
	if _, _, err := refreshEffectiveToken(bufio.NewReader(strings.NewReader(""))); err != nil {
		t.Fatalf("refreshEffectiveToken: %v", err)
	}

	if saved := decodeTOMLFile(t, globalPath); saved.Server.Token != fake.lastToken(t) {
		t.Errorf("global server.token = %q, want %q", saved.Server.Token, fake.lastToken(t))
	}
	if saved := decodeTOMLFile(t, projectPath); saved.Server.Token != "" {
		t.Errorf("project server.token = %q, a tokenless ws.toml must stay tokenless", saved.Server.Token)
	}
}

// The two credential rejections a user cannot fix by retrying must name the
// refresh command and, for scopes, the missing scope.
func TestPrintCredentialHintNamesRefresh(t *testing.T) {
	previousStderr := stderr
	t.Cleanup(func() { stderr = previousStderr })

	cases := []struct {
		name string
		err  *APIError
		want []string
	}{
		{
			name: "missing scope (upper snake codes)",
			err: &APIError{
				Status:  http.StatusForbidden,
				Code:    "INSUFFICIENT_PERMISSION",
				Message: "Token does not have required permissions",
				Details: map[string]any{"required": []string{"workflows:read"}},
			},
			want: []string{"workflows:read", "ws init --refresh"},
		},
		{
			name: "missing scope (lower snake codes)",
			err: &APIError{
				Status:  http.StatusForbidden,
				Code:    "insufficient_permission",
				Message: "Token lacks a required scope",
				Details: map[string]any{"required": []any{"workflows:read"}},
			},
			want: []string{"workflows:read", "ws init --refresh"},
		},
		{
			name: "expired token",
			err: &APIError{
				Status:  http.StatusUnauthorized,
				Code:    "token_expired",
				Message: "Token has expired",
			},
			want: []string{"expired", "ws init --refresh"},
		},
		{
			name: "workspace denial stays quiet",
			err: &APIError{
				Status:  http.StatusForbidden,
				Code:    "forbidden",
				Message: "You do not have permission to view this workspace",
			},
			want: nil,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var buf bytes.Buffer
			stderr = &buf
			printCredentialHint(tc.err)
			if len(tc.want) == 0 {
				if buf.Len() != 0 {
					t.Errorf("unexpected hint for non-credential denial:\n%s", buf.String())
				}
				return
			}
			for _, want := range tc.want {
				if !strings.Contains(buf.String(), want) {
					t.Errorf("hint missing %q:\n%s", want, buf.String())
				}
			}
		})
	}
}
