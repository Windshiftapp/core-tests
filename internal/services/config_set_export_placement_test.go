//go:build test

package services

import (
	"context"
	"strconv"
	"strings"
	"testing"

	"windshift/internal/repository"
	"windshift/internal/testutils"
)

// Placement flows through the template only when it is not the sidebar
// default: "main" is exported, the sidebar is omitted so bundles written
// before placement existed stay byte-identical.
func TestConfigSetExportPlacement(t *testing.T) {
	env := newConfigSetTplTestEnv(t)
	repo := repository.NewConfigurationSetRepository(env.db)
	exp := NewConfigSetExportService(env.db, repo)

	prefix := strings.ReplaceAll(t.Name(), "/", "_")
	richID := testutils.InsertID(t, env.db, `
		INSERT INTO custom_field_definitions (name, field_type, description, required, options, display_order, system_default)
		VALUES (?, 'richtext', '', false, '', 1, false)
	`, prefix+"-Acceptance")

	var screenID int
	if err := env.db.QueryRow(`SELECT id FROM screens WHERE name = ?`, prefix+"-Screen").Scan(&screenID); err != nil {
		t.Fatalf("find screen: %v", err)
	}
	if _, err := env.db.Exec(`
		INSERT INTO screen_fields (screen_id, field_type, field_identifier, display_order, is_required, field_width, placement)
		VALUES (?, 'custom', ?, 2, false, 'full', 'main')
	`, screenID, strconv.Itoa(richID)); err != nil {
		t.Fatalf("insert main field: %v", err)
	}

	tpl, err := exp.Export(context.Background(), env.configSetID, nil)
	if err != nil {
		t.Fatalf("export: %v", err)
	}
	if len(tpl.Payload.Screens) != 1 {
		t.Fatalf("screens = %+v", tpl.Payload.Screens)
	}
	placementByField := map[string]string{}
	for _, field := range tpl.Payload.Screens[0].Fields {
		if field.FieldKind == "custom" {
			placementByField[field.CustomFieldName] = field.Placement
		}
	}
	if got := placementByField[prefix+"-Acceptance"]; got != "main" {
		t.Errorf("main field placement = %q, want main", got)
	}
	if got, ok := placementByField[prefix+"-Severity"]; !ok || got != "" {
		t.Errorf("sidebar field placement = %q (present=%v), want omitted", got, ok)
	}
}
