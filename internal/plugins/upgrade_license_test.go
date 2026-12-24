//go:build test && !noplugins

package plugins

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

func upgradeManifest(version string) []byte {
	return []byte(fmt.Sprintf(`{"name":"licensed-upgrade","version":%q,"entryPoint":"plugin.wasm","capabilities":["sso.multi-provider"],"permissions":["process.exec"]}`, version))
}

func TestUpgradePreservesInstalledLicense(t *testing.T) {
	for _, legacy := range []bool{false, true} {
		t.Run(fmt.Sprintf("legacy=%t", legacy), func(t *testing.T) {
			root := t.TempDir()
			calls := 0
			verifier := func(name string, token []byte) error {
				calls++
				if name != "licensed-upgrade" {
					return os.ErrPermission
				}
				return verifierForTest(name, token)
			}
			m := NewManager(root, WithLicenseVerifier(verifier))
			t.Cleanup(func() { _ = m.Close() })
			v1 := buildZip(t, []zipEntry{{"manifest.json", upgradeManifest("1")}, {"plugin.wasm", minimalCapabilityModule()}, {"assets/stale.js", []byte("stale")}})
			if err := m.UploadPluginWithLicense("", v1, []byte(validToken)); err != nil {
				t.Fatal(err)
			}
			before := calls
			if legacy {
				if err := m.UploadPluginLegacy("licensed-upgrade", minimalCapabilityModule(), upgradeManifest("2")); err != nil {
					t.Fatal(err)
				}
			} else {
				v2 := buildZip(t, []zipEntry{{"manifest.json", upgradeManifest("2")}, {"plugin.wasm", minimalCapabilityModule()}})
				if err := m.UploadPlugin("", v2); err != nil {
					t.Fatal(err)
				}
			}
			assertLicensedUpgrade(t, m, root, "2", validToken)
			if calls <= before {
				t.Fatal("inherited license was not reverified")
			}
			if _, err := os.Stat(filepath.Join(root, "licensed-upgrade", "assets", "stale.js")); !os.IsNotExist(err) {
				t.Fatalf("stale asset remains: %v", err)
			}
			reloaded := loadManager(t, root, verifier)
			assertLicensedUpgrade(t, reloaded, root, "2", validToken)
		})
	}
}

func TestUpgradeLicenseReplacementAndRollback(t *testing.T) {
	root := t.TempDir()
	verifier := func(name string, token []byte) error {
		if name == "licensed-upgrade" && (string(token) == validToken || string(token) == "replacement") {
			return nil
		}
		return os.ErrPermission
	}
	m := NewManager(root, WithLicenseVerifier(verifier))
	t.Cleanup(func() { _ = m.Close() })
	archive := func(version string, wasm []byte) []byte {
		return buildZip(t, []zipEntry{{"manifest.json", upgradeManifest(version)}, {"plugin.wasm", wasm}})
	}
	if err := m.UploadPluginWithLicense("", archive("1", minimalCapabilityModule()), []byte(validToken)); err != nil {
		t.Fatal(err)
	}
	if err := m.UploadPluginWithLicense("", archive("2", minimalCapabilityModule()), []byte("invalid")); err == nil {
		t.Fatal("invalid replacement accepted")
	}
	assertLicensedUpgrade(t, m, root, "1", validToken)
	if err := m.UploadPluginWithLicense("", archive("2", []byte("invalid wasm")), []byte("replacement")); err == nil {
		t.Fatal("invalid code accepted")
	}
	assertLicensedUpgrade(t, m, root, "1", validToken)
	if err := m.UploadPluginWithLicense("other", archive("2", minimalCapabilityModule()), nil); err == nil {
		t.Fatal("identity mismatch accepted")
	}
	assertLicensedUpgrade(t, m, root, "1", validToken)
	if err := m.UploadPluginWithLicense("", archive("2", minimalCapabilityModule()), []byte("replacement")); err != nil {
		t.Fatal(err)
	}
	assertLicensedUpgrade(t, m, root, "2", "replacement")
}

func TestUpgradeRechecksInheritedLicenseAndDoesNotShareIt(t *testing.T) {
	root := t.TempDir()
	valid := true
	verifier := func(name string, token []byte) error {
		if valid && name == "licensed-upgrade" {
			return verifierForTest(name, token)
		}
		return os.ErrPermission
	}
	m := NewManager(root, WithLicenseVerifier(verifier))
	t.Cleanup(func() { _ = m.Close() })
	archive := buildZip(t, []zipEntry{{"manifest.json", upgradeManifest("1")}, {"plugin.wasm", minimalCapabilityModule()}})
	if err := m.UploadPluginWithLicense("", archive, []byte(validToken)); err != nil {
		t.Fatal(err)
	}
	valid = false
	if err := m.UploadPlugin("", archive); err != nil {
		t.Fatal(err)
	}
	p, _ := m.GetPlugin("licensed-upgrade")
	if p.Licensed || len(p.Permissions) != 0 || m.HasCapability("sso.multi-provider") {
		t.Fatalf("invalid inherited license retained privileges: %+v", p)
	}
	stored, err := os.ReadFile(filepath.Join(root, "licensed-upgrade", licenseTokenFileName))
	if err != nil || string(stored) != validToken {
		t.Fatalf("stored token = %q, %v", stored, err)
	}
	other := buildCapabilityPluginZip(t, "other", minimalCapabilityModule())
	if err := m.UploadPlugin("", other); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, "other", licenseTokenFileName)); !os.IsNotExist(err) {
		t.Fatalf("other plugin inherited a license: %v", err)
	}
}

func TestUpgradeDoesNotInheritLicenseFromMismatchedInstalledManifest(t *testing.T) {
	root := t.TempDir()
	dir := writeCapabilityPlugin(t, root, "other")
	writeLicense(t, dir, validToken)
	if err := os.Rename(dir, filepath.Join(root, "licensed-upgrade")); err != nil {
		t.Fatal(err)
	}
	m := NewManager(root, WithLicenseVerifier(verifierForTest))
	t.Cleanup(func() { _ = m.Close() })
	archive := buildZip(t, []zipEntry{{"manifest.json", upgradeManifest("2")}, {"plugin.wasm", minimalCapabilityModule()}})
	if err := m.UploadPlugin("", archive); err == nil {
		t.Fatal("inherited a token from a mismatched installed identity")
	}
	stored, err := os.ReadFile(filepath.Join(root, "licensed-upgrade", licenseTokenFileName))
	if err != nil || string(stored) != validToken {
		t.Fatalf("installed license changed after rejection: %q, %v", stored, err)
	}
}

func assertLicensedUpgrade(t *testing.T, m *Manager, root, version, token string) {
	t.Helper()
	p, ok := m.GetPlugin("licensed-upgrade")
	if !ok || p.Manifest.Version != version || !p.Licensed {
		t.Fatalf("plugin = %+v, want licensed version %s", p, version)
	}
	if !m.HasCapability("sso.multi-provider") {
		t.Fatal("licensed capability missing")
	}
	if len(p.Permissions) != 1 || p.Permissions[0] != PermissionProcessExec {
		t.Fatalf("permissions = %v", p.Permissions)
	}
	stored, err := os.ReadFile(filepath.Join(root, "licensed-upgrade", licenseTokenFileName))
	if err != nil || string(stored) != token {
		t.Fatalf("stored license = %q, %v; want %q", stored, err, token)
	}
}
