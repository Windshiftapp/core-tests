//go:build test

package server

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"windshift/internal/config"
	"windshift/internal/licensing"
)

// pluginLicenseTestConfig is the minimum config server.New needs to reach the
// plugin-license wiring with a real SQLite database.
func pluginLicenseTestConfig(t *testing.T) Config {
	t.Helper()
	const sessionSecret = "test-session-secret-for-plugin-license"
	t.Setenv("SESSION_SECRET", sessionSecret)
	return Config{
		Port:           "0",
		DisableCSRF:    true,
		SilentMode:     true,
		AttachmentPath: t.TempDir(),
		DB: config.DBConfig{
			SQLitePath:    filepath.Join(t.TempDir(), "plugin-license.db"),
			MaxReadConns:  10,
			MaxWriteConns: 1,
		},
		Auth: config.AuthConfig{SessionSecret: sessionSecret},
	}
}

func TestResolvePluginLicenseVerifier(t *testing.T) {
	publicKey, privateKey, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("generate ed25519 key: %v", err)
	}
	const instanceID = "1A2B-3C4D-5E6F-7081"
	validKey := base64.StdEncoding.EncodeToString(publicKey)
	wrongSizeKey := base64.StdEncoding.EncodeToString([]byte("not-a-32-byte-key"))

	tests := []struct {
		name          string
		licensePubKey string
		instanceID    string
		instanceErr   error
		wantErr       bool
		wantVerifier  bool
	}{
		{
			name:          "unset key leaves enforcement intentionally off",
			licensePubKey: "",
		},
		{
			name:          "malformed base64 key is rejected",
			licensePubKey: "not base64!",
			instanceID:    instanceID,
			wantErr:       true,
		},
		{
			name:          "wrong key size is rejected",
			licensePubKey: wrongSizeKey,
			instanceID:    instanceID,
			wantErr:       true,
		},
		{
			name:          "missing instance identity is rejected",
			licensePubKey: validKey,
			instanceErr:   errors.New("load instance id: database unavailable"),
			wantErr:       true,
		},
		{
			name:          "valid key enables enforcement",
			licensePubKey: validKey,
			instanceID:    instanceID,
			wantVerifier:  true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			verifier, err := resolvePluginLicenseVerifier(tt.licensePubKey, tt.instanceID, tt.instanceErr)

			if tt.wantErr {
				if err == nil {
					t.Fatal("resolvePluginLicenseVerifier() = nil error, want failure")
				}
				if verifier != nil {
					t.Fatal("resolvePluginLicenseVerifier() returned a verifier alongside an error")
				}
				return
			}
			if err != nil {
				t.Fatalf("resolvePluginLicenseVerifier() unexpected error: %v", err)
			}
			if gotVerifier := verifier != nil; gotVerifier != tt.wantVerifier {
				t.Fatalf("verifier present = %v, want %v", gotVerifier, tt.wantVerifier)
			}
			if !tt.wantVerifier {
				return
			}

			// The produced verifier is what the plugin manager gates on, so pin
			// its accept/deny contract here.
			token, err := licensing.Sign(licensing.License{Plugin: "windshift-pro", InstanceID: instanceID}, privateKey)
			if err != nil {
				t.Fatalf("sign license: %v", err)
			}
			if err := verifier("windshift-pro", []byte(token)); err != nil {
				t.Fatalf("verifier rejected a license issued for this install: %v", err)
			}
			if err := verifier("windshift-pro", nil); err == nil {
				t.Fatal("verifier accepted a plugin with no license")
			}
			otherHostToken, err := licensing.Sign(licensing.License{Plugin: "windshift-pro", InstanceID: "OTHER-INSTALL-ID"}, privateKey)
			if err != nil {
				t.Fatalf("sign foreign license: %v", err)
			}
			if err := verifier("windshift-pro", []byte(otherHostToken)); !errors.Is(err, licensing.ErrLicenseWrongHost) {
				t.Fatalf("verifier error for a foreign install = %v, want %v", err, licensing.ErrLicenseWrongHost)
			}
		})
	}
}

// TestNewRefusesUnusablePluginLicensePubKey pins WI-2107: an explicitly
// configured but unusable public key must stop startup instead of silently
// disabling license enforcement.
func TestNewRefusesUnusablePluginLicensePubKey(t *testing.T) {
	tests := []struct {
		name          string
		licensePubKey string
	}{
		{name: "malformed base64", licensePubKey: "not base64!"},
		{name: "wrong key size", licensePubKey: base64.StdEncoding.EncodeToString([]byte("not-a-32-byte-key"))},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg := pluginLicenseTestConfig(t)
			cfg.Plugins.LicensePubKey = tt.licensePubKey

			srv, err := New(cfg)
			if err == nil {
				ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
				defer cancel()
				_ = srv.Shutdown(ctx)
				t.Fatal("New succeeded with an unusable PLUGIN_LICENSE_PUBKEY; enforcement would be off")
			}
			if srv != nil {
				t.Fatal("New returned a server alongside an error")
			}
			if !strings.Contains(err.Error(), "PLUGIN_LICENSE_PUBKEY") {
				t.Fatalf("New error = %v, want it to name PLUGIN_LICENSE_PUBKEY", err)
			}
		})
	}
}

// TestNewPluginLicenseStartupPaths covers the two configurations that must keep
// working: enforcement intentionally unconfigured, and a valid configured key.
func TestNewPluginLicenseStartupPaths(t *testing.T) {
	publicKey, _, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("generate ed25519 key: %v", err)
	}

	tests := []struct {
		name          string
		licensePubKey string
	}{
		{name: "enforcement intentionally unconfigured", licensePubKey: ""},
		{name: "valid configured enforcement", licensePubKey: base64.StdEncoding.EncodeToString(publicKey)},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg := pluginLicenseTestConfig(t)
			cfg.Plugins.LicensePubKey = tt.licensePubKey

			srv, err := New(cfg)
			if err != nil {
				t.Fatalf("New: %v", err)
			}
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			if err := srv.Shutdown(ctx); err != nil {
				t.Fatalf("Shutdown: %v", err)
			}
		})
	}
}
