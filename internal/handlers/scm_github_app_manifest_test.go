//go:build test

package handlers

import "testing"

func TestBuildGitHubAppManifestRequestsRepositoryHooks(t *testing.T) {
	manifest := buildGitHubAppManifest("https://windshift.example.com", "Windshift-test")
	permissions, ok := manifest["default_permissions"].(map[string]string)
	if !ok {
		t.Fatalf("default_permissions type = %T", manifest["default_permissions"])
	}
	if permissions["repository_hooks"] != "write" {
		t.Fatalf("repository_hooks = %q, want write", permissions["repository_hooks"])
	}
	if _, exists := permissions["webhooks"]; exists {
		t.Fatal("manifest used the display name webhooks instead of repository_hooks")
	}
}
