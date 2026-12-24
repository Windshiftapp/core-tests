package config

import (
	"bytes"
	"embed"
	"flag"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// loadForTest runs Load with the given CLI args and environment, isolated from
// the process's real flag set and args.
func loadForTest(t *testing.T, args []string, env map[string]string) Config {
	t.Helper()

	previousCommandLine := flag.CommandLine
	previousArgs := os.Args
	t.Cleanup(func() {
		flag.CommandLine = previousCommandLine
		os.Args = previousArgs
	})

	flag.CommandLine = flag.NewFlagSet("windshift-test", flag.ContinueOnError)
	os.Args = append([]string{"windshift-test"}, args...)
	t.Setenv("SSO_SECRET", "test-session-secret")
	t.Setenv("WINDSHIFT_MEMORY_LIMIT_MB", "")
	t.Setenv("HOST", "")
	t.Setenv("PORT", "")
	t.Setenv("USE_PROXY", "")
	for k, v := range env {
		t.Setenv(k, v)
	}
	return Load(embed.FS{}, make(chan os.Signal, 1))
}

// TestLoadPortShorthandPrecedence pins the -port/-p reconciliation: an
// explicitly supplied value is honored even when it equals the default, the
// shorthand wins when both aliases are supplied, and PORT is a fallback.
func TestLoadPortShorthandPrecedence(t *testing.T) {
	tests := []struct {
		name string
		args []string
		env  map[string]string
		want string
	}{
		{name: "default when nothing is supplied", want: "8080"},
		{name: "explicit long form", args: []string{"-port=9090"}, want: "9090"},
		{name: "explicit long form equal to default", args: []string{"-port=8080"}, want: "8080"},
		{name: "explicit shorthand", args: []string{"-p=9090"}, want: "9090"},
		{name: "explicit shorthand equal to default", args: []string{"-p=8080"}, want: "8080"},
		{name: "shorthand default beats long zero", args: []string{"-port=0", "-p=8080"}, want: "8080"},
		{name: "shorthand wins regardless of flag order", args: []string{"-p=8080", "-port=0"}, want: "8080"},
		{name: "shorthand non-default beats long", args: []string{"-port=0", "-p=9191"}, want: "9191"},
		{name: "PORT alone", env: map[string]string{"PORT": "7070"}, want: "7070"},
		{name: "explicit shorthand beats PORT", args: []string{"-p=8080"}, env: map[string]string{"PORT": "7070"}, want: "8080"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg := loadForTest(t, tt.args, tt.env)
			if cfg.Port != tt.want {
				t.Fatalf("Port = %q, want %q", cfg.Port, tt.want)
			}
		})
	}
}

// TestLoadUseProxyExplicit pins USE_PROXY handling: an explicit false is as
// explicit as an explicit true, so downstream auto-detection must not override
// it; only omitting both sources leaves auto-detection in charge.
func TestLoadUseProxyExplicit(t *testing.T) {
	tests := []struct {
		name         string
		args         []string
		env          map[string]string
		wantProxy    bool
		wantExplicit bool
	}{
		{name: "unset leaves auto-detection in charge", wantProxy: false, wantExplicit: false},
		{name: "environment true", env: map[string]string{"USE_PROXY": "true"}, wantProxy: true, wantExplicit: true},
		{name: "environment false is explicit", env: map[string]string{"USE_PROXY": "false"}, wantProxy: false, wantExplicit: true},
		{name: "environment zero is explicit false", env: map[string]string{"USE_PROXY": "0"}, wantProxy: false, wantExplicit: true},
		{name: "flag true", args: []string{"-use-proxy=true"}, wantProxy: true, wantExplicit: true},
		{name: "flag false is explicit", args: []string{"-use-proxy=false"}, wantProxy: false, wantExplicit: true},
		{name: "flag enables proxy despite environment", args: []string{"-use-proxy=true"}, env: map[string]string{"USE_PROXY": "false"}, wantProxy: true, wantExplicit: true},
		{name: "flag disables proxy despite environment", args: []string{"-use-proxy=false"}, env: map[string]string{"USE_PROXY": "true"}, wantProxy: false, wantExplicit: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg := loadForTest(t, tt.args, tt.env)
			if cfg.UseProxy != tt.wantProxy {
				t.Fatalf("UseProxy = %v, want %v", cfg.UseProxy, tt.wantProxy)
			}
			if cfg.UseProxyExplicit != tt.wantExplicit {
				t.Fatalf("UseProxyExplicit = %v, want %v", cfg.UseProxyExplicit, tt.wantExplicit)
			}
		})
	}
}

func TestLoadProxyTrustMode(t *testing.T) {
	for _, tt := range []struct{ name, mode, want string }{
		{"upgrade without a mode", "", "legacy"},
		{"new installation template", "strict", "strict"},
		{"explicit legacy", "legacy", "legacy"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			cfg := loadForTest(t, nil, map[string]string{"PROXY_TRUST_MODE": tt.mode})
			if cfg.ProxyTrustMode != tt.want {
				t.Fatalf("ProxyTrustMode = %q, want %q", cfg.ProxyTrustMode, tt.want)
			}
		})
	}
}

func TestLoadServerFlagsOverrideDockerDefaults(t *testing.T) {
	cfg := loadForTest(t, []string{
		"--port", "3000", "--db", "/other.db", "--attachment-path=/files", "--ai-prompts-dir=/prompts",
	}, map[string]string{
		"PORT": "8080", "DB_PATH": "/data/windshift.db", "ATTACHMENT_PATH": "/data/attachments",
		"PLUGIN_DIR": "/data/plugins", "AI_PROMPTS_DIR": "/data/prompts", "STORAGE_BACKEND": "local",
	})
	if cfg.Port != "3000" || cfg.DB.SQLitePath != "/other.db" || cfg.AttachmentPath != "/files" || cfg.Storage.LocalPath != "/files" {
		t.Errorf("port=%q db=%q attachment=%q storage=%q", cfg.Port, cfg.DB.SQLitePath, cfg.AttachmentPath, cfg.Storage.LocalPath)
	}
	if cfg.LLM.PromptsDir != "/prompts" || cfg.Plugins.Dir != "/data/plugins" {
		t.Errorf("prompts=%q plugins=%q", cfg.LLM.PromptsDir, cfg.Plugins.Dir)
	}
}

func TestLoadBooleanFlagsCanDisableEnvironmentSettings(t *testing.T) {
	env := map[string]string{
		"SSH_ENABLED": "yes", "MCP_ENABLED": "1", "DISABLE_PLUGINS": "true", "DISABLE_IP_RATE_LIMIT": "true",
		"ENABLE_ADMIN_FALLBACK": "true", "CODING_AGENT_ENABLED": "true", "ALLOW_INSECURE_HTTP": "true", "H2C_ENABLED": "true",
	}
	for _, tc := range []struct {
		name string
		args []string
		want bool
	}{
		{name: "environment alone", want: true},
		{name: "explicit false", args: []string{
			"--ssh=false", "--mcp=false", "--disable-plugins=false", "--disable-ip-rate-limit=false",
			"--enable-fallback=false", "--enable-coding-agent=false", "--allow-insecure-http=false", "--h2c=false",
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg := loadForTest(t, tc.args, env)
			for name, got := range map[string]bool{
				"ssh": cfg.SSH.Enabled, "mcp": cfg.MCPEnabled, "plugins disabled": cfg.Plugins.Disabled,
				"rate limit disabled": cfg.DisableIPRateLimit, "admin fallback": cfg.EnableAdminFallback,
				"coding agent": cfg.CodingAgent.Enabled, "insecure HTTP": cfg.AllowInsecureHTTP, "h2c": cfg.H2CEnabled,
			} {
				if got != tc.want {
					t.Errorf("%s = %t, want %t", name, got, tc.want)
				}
			}
		})
	}
}

func TestLoadPoolAndRequestLimits(t *testing.T) {
	env := map[string]string{
		"MAX_READ_CONNS": "18", "MAX_WRITE_CONNS": "3", "POSTGRES_REPLICA_COUNT": "4",
		"POSTGRES_CONNECTION_HEADROOM": "12", "DB_REQUEST_TIMEOUT": "9s", "POSTGRES_CONNECTION_STRING": "",
		"DB_TYPE": "sqlite", "DB_PATH": "", "MAX_USER_CONCURRENCY": "11", "MAX_TEMPLATE_SEED_ITEMS": "80", "WINDSHIFT_MEMORY_LIMIT_MB": "1024",
	}
	for _, tc := range []struct {
		name                      string
		args                      []string
		db                        DBConfig
		concurrency, seed, memory int
	}{
		{
			name:        "environment alone",
			db:          DBConfig{SQLitePath: "windshift.db", MaxReadConns: 18, MaxWriteConns: 3, ReplicaCount: 4, ConnectionHeadroom: 12, RequestTimeout: 9 * time.Second},
			concurrency: 11, seed: 80, memory: 1024,
		},
		{
			name: "explicit zero and defaults win",
			args: []string{"--max-read-conns=30", "--max-write-conns=1", "--postgres-replica-count=1", "--postgres-connection-headroom=0",
				"--db-request-timeout=12s", "--max-user-concurrency=0", "--max-template-seed-items=0", "--memory-limit-mb=2048"},
			db:          DBConfig{SQLitePath: "windshift.db", MaxReadConns: 30, MaxWriteConns: 1, ReplicaCount: 1, RequestTimeout: 12 * time.Second},
			concurrency: 0, seed: 0, memory: 2048,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg := loadForTest(t, tc.args, env)
			if cfg.DB != tc.db {
				t.Errorf("DB = %+v, want %+v", cfg.DB, tc.db)
			}
			if cfg.MaxUserConcurrency != tc.concurrency || cfg.MaxTemplateSeedItems != tc.seed || cfg.Memory.LimitMB != tc.memory {
				t.Errorf("concurrency=%d seed=%d memory=%d", cfg.MaxUserConcurrency, cfg.MaxTemplateSeedItems, cfg.Memory.LimitMB)
			}
		})
	}
}

func TestLoadExplicitStringsAndPolicy(t *testing.T) {
	policy := filepath.Join(t.TempDir(), "policy.json")
	envPolicy := filepath.Join(t.TempDir(), "env.json")
	if err := os.WriteFile(policy, []byte(`{"limits":{"concurrent_requests":7}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(envPolicy, []byte(`{"limits":{"concurrent_requests":2}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg := loadForTest(t, []string{
		"--operator-policy=" + policy, "--base-url=https://public.example.com", "--context-path=", "--allowed-hosts=",
		"--log-level=info", "--log-format=text", "--ssh-port=23234", "--ssh-host=localhost",
		"--additional-proxies=", "--proxy-trust-mode=strict", "--tls-cert=cert", "--tls-key=key", "--llm-providers=",
	}, map[string]string{
		"WINDSHIFT_OPERATOR_POLICY": envPolicy, "BASE_URL": "https://old.example.com", "WINDSHIFT_CONTEXT_PATH": "/old", "ALLOWED_HOSTS": "old.example.com",
		"LOG_LEVEL": "debug", "LOG_FORMAT": "json", "SSH_PORT": "22", "SSH_HOST": "old.example.com", "WEBAUTHN_RP_ID": "",
		"ADDITIONAL_PROXIES": "10.0.0.1", "PROXY_TRUST_MODE": "legacy", "TLS_CERT": "other-cert", "TLS_KEY": "other-key", "LLM_PROVIDERS_FILE": "old.json",
	})
	if cfg.OperatorPolicy.Limits.ConcurrentRequests != 7 || cfg.BaseURL != "https://public.example.com" || cfg.WebAuthn.RPID != "public.example.com" {
		t.Errorf("policy limit=%d base=%q RP ID=%q", cfg.OperatorPolicy.Limits.ConcurrentRequests, cfg.BaseURL, cfg.WebAuthn.RPID)
	}
	if cfg.ContextPath != "" || cfg.AllowedHosts != "" || cfg.AdditionalProxies != "" || cfg.LLM.ProvidersFile != "" {
		t.Errorf("explicit empty values lost: context=%q hosts=%q proxies=%q providers=%q", cfg.ContextPath, cfg.AllowedHosts, cfg.AdditionalProxies, cfg.LLM.ProvidersFile)
	}
	if cfg.Logging.Level != "info" || cfg.Logging.Format != "text" || cfg.SSH.Port != "23234" || cfg.SSH.Host != "localhost" {
		t.Errorf("logging=%+v SSH=%+v", cfg.Logging, cfg.SSH)
	}
	if cfg.ProxyTrustMode != "strict" || cfg.TLSCertPath != "cert" || cfg.TLSKeyPath != "key" {
		t.Errorf("proxy trust=%q cert=%q key=%q", cfg.ProxyTrustMode, cfg.TLSCertPath, cfg.TLSKeyPath)
	}
}

func TestLoadPostgresFlagPrecedence(t *testing.T) {
	for _, tc := range []struct {
		name string
		args []string
		want string
	}{
		{name: "environment alone", want: "postgres://env-secret@db/app"},
		{name: "long", args: []string{"--postgres-connection-string=long"}, want: "long"},
		{name: "short", args: []string{"--pg-conn=short"}, want: "short"},
		{name: "long wins over short", args: []string{"--postgres-connection-string=long", "--pg-conn=short"}, want: "long"},
		{name: "explicit empty suppresses split fallback", args: []string{"--pg-conn="}, want: ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg := loadForTest(t, tc.args, map[string]string{"POSTGRES_CONNECTION_STRING": "postgres://env-secret@db/app", "DB_TYPE": "postgres"})
			if cfg.DB.PostgresConn != tc.want {
				t.Errorf("PostgresConn = %q, want %q", cfg.DB.PostgresConn, tc.want)
			}
		})
	}
}

func TestLoadFlagHelpUsesBuiltInDefaults(t *testing.T) {
	loadForTest(t, nil, map[string]string{"HOST": "internal.example.com", "POSTGRES_CONNECTION_STRING": "postgres://env-secret@db/app"})
	var help bytes.Buffer
	flag.CommandLine.SetOutput(&help)
	flag.PrintDefaults()
	if bytes.Contains(help.Bytes(), []byte("env-secret")) || bytes.Contains(help.Bytes(), []byte("internal.example.com")) {
		t.Fatal("flag help exposed environment values")
	}
}

func TestLoadIgnoresInvalidEnvironmentWhenFlagIsExplicit(t *testing.T) {
	cfg := loadForTest(t, []string{"--memory-limit-mb=1024", "--context-path=/app"}, map[string]string{
		"WINDSHIFT_MEMORY_LIMIT_MB": "invalid", "WINDSHIFT_CONTEXT_PATH": "invalid",
	})
	if cfg.Memory.LimitMB != 1024 || cfg.ContextPath != "/app" {
		t.Fatalf("memory=%d context=%q", cfg.Memory.LimitMB, cfg.ContextPath)
	}
}
