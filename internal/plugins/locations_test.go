//go:build test && !noplugins

package plugins

import (
	"strings"
	"testing"
)

func TestFragmentRegistration(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ name, json, problem string }{
		{"unsupported", `"point":"bad","kind":"item"`, "unknown point"},
		{"invalidCondition", `"point":"board.actions","component":"a.html","when":{"workspaceIds":[0]}`, "condition IDs"},
		{"unsupportedCondition", `"point":"admin.tab","when":{"canEdit":true}`, "when is not supported"},
		{"mismatch", `"point":"item.detail.sidebar","kind":"item"`, "unsupported kind"},
		{"badComponent", `"point":"profile.tab","component":"../other.html"`, "canonical"},
		{"missingTarget", `"point":"item.detail.actions","target":{"reveal":"other:panel"}`, "invalid reveal"},
		{"missingSection", `"point":"board.actions","component":"a.html","section":"other:group"`, "invalid section"},
		{"adminOnly", `"point":"manage.navigation","component":"a.html"`, "management capability"},
		{"privateAsset", `"point":"portal.home.content","component":"a.html"`, "public asset"},
		{"collision", `"point":"admin.tab"},{"id":"sample","label":"More","point":"admin.sso.tab"`, "duplicate id"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			root := t.TempDir()
			dir := writeEditorPlugin(t, root, "demo", `{"id":"sample","label":"Test",`+tc.json+`}`)
			m := NewManager(root)
			t.Cleanup(func() { _ = m.Close() })
			err := m.LoadPlugin(dir)
			if err == nil || !strings.Contains(err.Error(), tc.problem) || !strings.Contains(err.Error(), "demo:sample") {
				t.Fatalf("expected %s for demo:sample, got %v", tc.problem, err)
			}
			if got := m.GetExtensions(); len(got) != 0 {
				t.Fatalf("invalid plugin registered: %v", got)
			}
		})
	}
}

func TestFragmentDiscovery(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	dir := writeEditorPlugin(t, root, "demo", `
	{"point":"item.detail.actions","id":"show","label":"Show","section":"demo:build","target":{"reveal":"demo:report"}},
	{"point":"item.detail.actions","id":"build","kind":"section","label":"Build"},
	{"point":"item.detail.sidebar","id":"report","component":"report.html","label":"Report"},
	{"point":"admin.tab","id":"config","label":"Config","section":"users-access"},
	{"point":"manage.navigation","id":"rules","label":"Rules","component":"settings.html","capability":"canManageChannels"},
	{"point":"global.navigation","id":"last","label":"Last","component":"page.html","order":20},
	{"point":"global.navigation","id":"first","label":"First","component":"first.html","order":10},
	{"point":"global.navigation","id":"another","label":"Another","component":"another.html","order":10},
	{"point":"portal.navigation","id":"help","component":"public/help.html","label":"Help"}],
	"assets":[{"path":"public/*","auth":"none"}`)
	m := NewManager(root, WithAllowPublicRoutes(true))
	t.Cleanup(func() { _ = m.Close() })
	if err := m.LoadPlugin(dir); err != nil {
		t.Fatal(err)
	}
	customer := m.VisibleExtensions(true, false)
	if len(customer) != 1 || len(customer["portal.navigation"]) != 1 {
		t.Fatalf("customer discovery: %+v", customer)
	}
	staff := m.VisibleExtensions(false, false)
	if len(staff["portal.navigation"]) != 0 || len(staff["admin.tab"]) != 0 || len(staff["manage.navigation"]) != 1 {
		t.Fatalf("staff discovery: %+v", staff)
	}
	admin := m.VisibleExtensions(false, true)
	if len(admin["portal.navigation"]) != 0 || len(admin["manage.navigation"]) != 0 || len(admin["admin.tab"]) != 1 {
		t.Fatalf("admin discovery: %+v", admin)
	}
	if got := admin["global.navigation"]; len(got) != 3 || got[0].ID != "another" || got[1].ID != "first" || got[2].ID != "last" {
		t.Fatalf("order: %+v", got)
	}
	if got := staff["item.detail.actions"]; len(got) != 2 || got[1].Target.Reveal != "demo:report" || got[1].Section != "demo:build" {
		t.Fatalf("actions: %+v", got)
	}
}
