//go:build test

package config

import (
	"encoding/json"
	"errors"
	"log/slog"
	"os"
	"os/exec"
	"reflect"
	"testing"
)

func postgresSSLModeTestEnv(mode string) map[string]string {
	return map[string]string{
		"DB_TYPE": "postgres", "POSTGRES_CONNECTION_STRING": "",
		"POSTGRES_HOST": "db.example", "POSTGRES_PORT": "5432",
		"POSTGRES_USER": "windshift", "POSTGRES_PASSWORD": "secret",
		"POSTGRES_DB": "windshift", "POSTGRES_SSLMODE": mode,
	}
}

func TestLoadPostgresSSLModeSupported(t *testing.T) {
	for _, tt := range []struct{ raw, want string }{
		{"", "disable"}, {" \t", "disable"}, {"disable", "disable"},
		{"allow", "allow"}, {"prefer", "prefer"}, {" ALLOW ", "allow"}, {" Prefer\t", "prefer"},
		{"require", "require"}, {"verify-ca", "verify-ca"}, {"verify-full", "verify-full"},
		{" REQUIRE ", "require"}, {" Verify-Full\t", "verify-full"},
	} {
		t.Run(tt.raw, func(t *testing.T) {
			cfg := loadForTest(t, nil, postgresSSLModeTestEnv(tt.raw))
			want := "postgresql://windshift:secret@db.example:5432/windshift?sslmode=" + tt.want
			if cfg.DB.PostgresConn != want {
				t.Fatalf("PostgresConn = %q, want %q", cfg.DB.PostgresConn, want)
			}
		})
	}
}

func TestLoadPostgresSSLModeRejectsUnsupported(t *testing.T) {
	const childEnv = "WINDSHIFT_TEST_POSTGRES_SSLMODE_CHILD"
	if os.Getenv(childEnv) == "1" {
		slog.SetDefault(slog.New(slog.NewJSONHandler(os.Stderr, &slog.HandlerOptions{
			ReplaceAttr: func(_ []string, attr slog.Attr) slog.Attr {
				if attr.Key == slog.TimeKey {
					return slog.Attr{}
				}
				return attr
			},
		})))
		loadForTest(t, nil, postgresSSLModeTestEnv(os.Getenv("POSTGRES_SSLMODE")))
		return
	}
	for _, mode := range []string{"required", "verify_full", "unsupported"} {
		t.Run(mode, func(t *testing.T) {
			t.Setenv("POSTGRES_SSLMODE", mode)
			cmd := exec.Command(os.Args[0], "-test.run=^TestLoadPostgresSSLModeRejectsUnsupported$")
			cmd.Env = append(os.Environ(), childEnv+"=1")
			output, err := cmd.CombinedOutput()
			var exitErr *exec.ExitError
			if !errors.As(err, &exitErr) || exitErr.ExitCode() != 1 {
				t.Fatalf("expected config validation exit 1, got %v; output: %s", err, output)
			}
			var got map[string]string
			if err := json.Unmarshal(output, &got); err != nil {
				t.Fatalf("expected a configuration error record, got %q: %v", output, err)
			}
			want := map[string]string{
				"level": "ERROR", "sslmode": mode,
				"msg": "FATAL: POSTGRES_SSLMODE must be one of disable, allow, prefer, require, verify-ca, verify-full",
			}
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("configuration error = %#v, want %#v", got, want)
			}
		})
	}
}

func TestLoadPostgresSSLModeDoesNotOverrideDirectConnectionString(t *testing.T) {
	const dsn = "postgresql://custom:pw@direct.example/custom?sslmode=verify-full&application_name=custom"
	for _, tt := range []struct {
		name   string
		args   []string
		envDSN string
	}{
		{name: "environment", envDSN: dsn},
		{name: "long flag", args: []string{"-postgres-connection-string=" + dsn}},
		{name: "short flag", args: []string{"-pg-conn=" + dsn}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			env := postgresSSLModeTestEnv("allow")
			env["POSTGRES_CONNECTION_STRING"] = tt.envDSN
			cfg := loadForTest(t, tt.args, env)
			if cfg.DB.PostgresConn != dsn {
				t.Fatalf("PostgresConn = %q, want unchanged %q", cfg.DB.PostgresConn, dsn)
			}
		})
	}
}

func TestLoadPostgresSSLModeIgnoredForSQLite(t *testing.T) {
	env := postgresSSLModeTestEnv("prefer")
	env["DB_TYPE"] = "sqlite"
	cfg := loadForTest(t, nil, env)
	if cfg.DB.PostgresConn != "" {
		t.Fatalf("SQLite unexpectedly configured PostgreSQL: %q", cfg.DB.PostgresConn)
	}
}
