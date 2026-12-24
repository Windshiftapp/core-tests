//go:build test && !noplugins

package handlers

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"windshift/internal/contextkeys"
	"windshift/internal/models"
	"windshift/internal/plugins"
)

// allowAllAssets lets the existing inline-serving test exercise the asset
// writer without an auth policy.
func allowAllAssets(next http.Handler) http.Handler { return next }

func requireUserAssets(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Test-User") == "" {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func requireAdminAssets(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Test-User") != "admin" {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func limitPublicAssets(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Public-Limit", "applied")
		next.ServeHTTP(w, r)
	})
}

// newPluginManagerWithAssetPolicy loads a plugin whose manifest declares a
// distinct auth policy per asset prefix, plus one undeclared asset.
func newPluginManagerWithAssetPolicy(t *testing.T) *plugins.Manager {
	t.Helper()

	root := t.TempDir()
	pluginDir := filepath.Join(root, "test-plugin")
	assetsDir := filepath.Join(pluginDir, "assets")
	for _, dir := range []string{
		filepath.Join(assetsDir, "public"),
		filepath.Join(assetsDir, "admin"),
		filepath.Join(assetsDir, "internal"),
	} {
		if err := os.MkdirAll(dir, 0o750); err != nil {
			t.Fatalf("create asset dir %s: %v", dir, err)
		}
	}

	manifest := []byte(`{
		"name": "test-plugin",
		"version": "1.0.0",
		"entryPoint": "plugin.wasm",
		"extensions": [
			{"point":"manage.navigation","capability":"canManageAssets","id":"assets","label":"Inventory","component":"top.html"},
			{"point":"manage.navigation","capability":"canManageChannels","id":"channels","label":"Channels","component":"top.html"},
			{"point":"admin.tab","id":"inventory","label":"Inventory","component":"admin/config.html"},
			{"point":"portal.home.content","id":"customer","label":"Customer","component":"public/index.html"}
		],
		"assets": [
			{"path": "public/*", "auth": "none"},
			{"path": "admin/*", "auth": "admin"},
			{"path": "internal/*", "auth": "session"}
		]
	}`)
	if err := os.WriteFile(filepath.Join(pluginDir, "manifest.json"), manifest, 0o600); err != nil {
		t.Fatalf("write manifest: %v", err)
	}
	if err := os.WriteFile(filepath.Join(pluginDir, "plugin.wasm"), minimalPluginModule(), 0o600); err != nil {
		t.Fatalf("write wasm: %v", err)
	}
	for _, rel := range []string{"public/app.js", "admin/config.html", "internal/secret.js", "top.html"} {
		if err := os.WriteFile(filepath.Join(assetsDir, rel), []byte("body:"+rel), 0o600); err != nil {
			t.Fatalf("write asset %s: %v", rel, err)
		}
	}

	manager := plugins.NewManager(root, plugins.WithAllowPublicRoutes(true))
	if err := manager.LoadPlugins(); err != nil {
		t.Fatalf("load plugins: %v", err)
	}
	return manager
}

type fragmentBoards bool

func (b fragmentBoards) OwnsBoardCollections(context.Context, int) (bool, error) { return bool(b), nil }

func TestFragmentDiscoveryAccess(t *testing.T) {
	t.Parallel()
	manager := newPluginManagerWithAssetPolicy(t)
	t.Cleanup(func() { _ = manager.Close() })
	handler := NewPluginHandler(manager, nil, nil, false)
	req := httptest.NewRequest(http.MethodGet, "/api/plugins/extensions", nil)
	req = req.WithContext(context.WithValue(req.Context(), contextkeys.User, &models.User{ID: 7}))
	discover := func() map[string][]plugins.Extension {
		t.Helper()
		w := httptest.NewRecorder()
		handler.GetExtensions(w, req)
		var got map[string][]plugins.Extension
		if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &got) != nil || got == nil {
			t.Fatalf("HTTP %d: %s", w.Code, w.Body.String())
		}
		return got
	}
	if got := discover(); len(got) != 0 {
		t.Fatalf("unexpected discovery: %+v", got)
	}
	for _, tc := range []struct {
		permission        string
		boards            fragmentBoards
		wantPoint, wantID string
	}{
		{"", false, "", ""},
		{"asset.manage", false, "manage.navigation", "assets"},
		{"", true, "manage.navigation", "channels"},
		{"system.admin", false, "admin.tab", "inventory"},
	} {
		handler.SetExtensionAccess(func(id int, key string) (bool, error) {
			return id == 7 && key == tc.permission, nil
		}, &stubAssetSetCapability{}, &stubChannelManagementCapability{}, tc.boards)
		got := discover()
		if tc.wantPoint == "" && len(got) == 0 {
			continue
		}
		list := got[tc.wantPoint]
		if len(got) != 1 || len(list) != 1 || list[0].ID != tc.wantID {
			t.Fatalf("access %+v: %+v", tc, got)
		}
	}
}

func TestFragmentCustomerBootstrap(t *testing.T) {
	t.Parallel()
	manager := newPluginManagerWithAssetPolicy(t)
	t.Cleanup(func() { _ = manager.Close() })
	handler, customer := customerBootstrapRequest(t)
	handler.SetPluginManager(manager)
	discover := func(req *http.Request) map[string][]plugins.Extension {
		t.Helper()
		w := httptest.NewRecorder()
		handler.GetUserBootstrap(w, req)
		var response PortalUserBootstrapResponse
		if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &response) != nil {
			t.Fatalf("HTTP %d: %s", w.Code, w.Body.String())
		}
		return response.Extensions
	}
	if got := discover(customer.WithContext(context.Background())); len(got) != 0 {
		t.Fatalf("anonymous discovery: %+v", got)
	}
	got := discover(customer)
	list := got["portal.home.content"]
	if len(got) != 1 || len(list) != 1 || list[0].ID != "customer" {
		t.Fatalf("customer discovery: %+v", got)
	}
}

func TestGetAssetEnforcesDeclaredAuth(t *testing.T) {
	manager := newPluginManagerWithAssetPolicy(t)
	t.Cleanup(func() { _ = manager.Close() })

	handler := NewPluginHandler(manager, nil, nil, false)
	handler.SetAssetAuth(requireUserAssets, requireAdminAssets, limitPublicAssets)

	cases := []struct {
		name            string
		asset           string
		user            string
		want            int
		wantPublicLimit bool
	}{
		{name: "public asset allows anonymous", asset: "public/app.js", want: http.StatusOK, wantPublicLimit: true},
		{name: "session asset rejects anonymous", asset: "internal/secret.js", want: http.StatusUnauthorized},
		{name: "session asset allows a user", asset: "internal/secret.js", user: "3", want: http.StatusOK},
		{name: "admin asset rejects a non-admin", asset: "admin/config.html", user: "3", want: http.StatusForbidden},
		{name: "admin asset allows an admin", asset: "admin/config.html", user: "admin", want: http.StatusOK},
		{name: "undeclared asset defaults to session", asset: "top.html", want: http.StatusUnauthorized},
		{name: "undeclared asset allows a user", asset: "top.html", user: "3", want: http.StatusOK},
		{name: "missing asset is not found for an authorized user", asset: "internal/missing.js", user: "3", want: http.StatusNotFound},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, "/api/plugins/test-plugin/assets/"+tc.asset, nil)
			req.SetPathValue("name", "test-plugin")
			req.SetPathValue("asset", tc.asset)
			if tc.user != "" {
				req.Header.Set("X-Test-User", tc.user)
			}
			rec := httptest.NewRecorder()

			handler.GetAsset(rec, req)

			if rec.Code != tc.want {
				t.Fatalf("status = %d, want %d; body: %s", rec.Code, tc.want, rec.Body.String())
			}
			gotLimit := rec.Header().Get("X-Public-Limit")
			if tc.wantPublicLimit && gotLimit != "applied" {
				t.Errorf("public limiter not applied: X-Public-Limit = %q", gotLimit)
			}
			if !tc.wantPublicLimit && gotLimit != "" {
				t.Errorf("public limiter applied to a non-public asset: %q", gotLimit)
			}
			if tc.want == http.StatusOK && rec.Header().Get("X-Frame-Options") != "SAMEORIGIN" {
				t.Errorf("X-Frame-Options = %q, want SAMEORIGIN", rec.Header().Get("X-Frame-Options"))
			}
			if tc.want == http.StatusOK && rec.Body.String() != "body:"+tc.asset {
				t.Errorf("asset content = %q, want %q", rec.Body.String(), "body:"+tc.asset)
			}
		})
	}
}

func TestGetAssetFailsClosedWithoutAuthWiring(t *testing.T) {
	manager := newPluginManagerWithAssetPolicy(t)
	t.Cleanup(func() { _ = manager.Close() })

	handler := NewPluginHandler(manager, nil, nil, false)

	req := httptest.NewRequest(http.MethodGet, "/api/plugins/test-plugin/assets/internal/secret.js", nil)
	req.SetPathValue("name", "test-plugin")
	req.SetPathValue("asset", "internal/secret.js")
	rec := httptest.NewRecorder()

	handler.GetAsset(rec, req)

	if rec.Code != http.StatusForbidden {
		t.Fatalf("status = %d, want 403 when auth middleware is not configured", rec.Code)
	}
}

func TestGetAssetRejectsEncodedTraversal(t *testing.T) {
	manager := newPluginManagerWithAssetPolicy(t)
	t.Cleanup(func() { _ = manager.Close() })
	handler := NewPluginHandler(manager, nil, nil, false)
	handler.SetAssetAuth(requireUserAssets, requireAdminAssets, limitPublicAssets)
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/plugins/{name}/assets/{asset...}", handler.GetAsset)

	for _, tc := range []struct {
		name string
		path string
		user string
	}{
		{name: "anonymous to session asset", path: "public/%2e%2e/internal/secret.js"},
		{name: "anonymous to admin asset", path: "public%2f..%2fadmin%2fconfig.html"},
		{name: "user to admin asset", path: "internal/%2e%2e/admin/config.html", user: "3"},
		{name: "anonymous to undeclared asset", path: "public/%2e%2e/top.html"},
		{name: "encoded dot segment", path: "public/%2e/app.js"},
		{name: "encoded repeated separator", path: "public/%2fapp.js"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, "/api/plugins/test-plugin/assets/"+tc.path, nil)
			req.Header.Set("X-Test-User", tc.user)
			rec := httptest.NewRecorder()
			mux.ServeHTTP(rec, req)

			if rec.Code != http.StatusNotFound {
				t.Fatalf("status = %d, want 404; body: %s", rec.Code, rec.Body.String())
			}
			if rec.Header().Get("X-Public-Limit") != "" {
				t.Fatal("invalid path reached the public asset middleware")
			}
			if strings.Contains(rec.Body.String(), "body:") {
				t.Fatalf("response disclosed asset content: %s", rec.Body.String())
			}
		})
	}
}
