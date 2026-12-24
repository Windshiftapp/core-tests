//go:build test

package services

import (
	"context"
	"strconv"
	"strings"
	"testing"

	"windshift/internal/models"
	"windshift/internal/repository"
	"windshift/internal/testutils"
)

func TestNormalizeScreenFieldHint(t *testing.T) {
	tests := []struct {
		name       string
		fieldType  string
		identifier string
		customType string
		hint       string
		want       string
	}{
		{
			name:       "description keeps guidance and line breaks",
			fieldType:  "system",
			identifier: "description",
			hint:       "  Steps to reproduce\r\nExpected result  ",
			want:       "Steps to reproduce\nExpected result",
		},
		{
			name:       "legacy default kind is a system field",
			fieldType:  "default",
			identifier: "description",
			hint:       "Describe the issue",
			want:       "Describe the issue",
		},
		{
			name:       "title keeps no guidance",
			fieldType:  "system",
			identifier: "title",
			hint:       "ignored",
			want:       "",
		},
		{
			name:       "text custom field keeps guidance",
			fieldType:  "custom",
			identifier: "7",
			customType: "text",
			hint:       "Production or staging?",
			want:       "Production or staging?",
		},
		{
			name:       "multi-line custom field keeps line breaks",
			fieldType:  "custom",
			identifier: "8",
			customType: "textarea",
			hint:       "One\nTwo",
			want:       "One\nTwo",
		},
		{
			name:       "rich text custom field keeps guidance",
			fieldType:  "custom",
			identifier: "9",
			customType: "richtext",
			hint:       "Use a list",
			want:       "Use a list",
		},
		{
			name:       "select custom field clears guidance",
			fieldType:  "custom",
			identifier: "10",
			customType: "select",
			hint:       "Pick one",
			want:       "",
		},
		{
			name:       "number custom field clears guidance",
			fieldType:  "custom",
			identifier: "11",
			customType: "number",
			hint:       "12",
			want:       "",
		},
		{
			name:       "markup is stripped",
			fieldType:  "system",
			identifier: "description",
			hint:       "<b>Steps</b> <em>expected</em>",
			want:       "Steps expected",
		},
		{
			name:       "guidance is capped at the rune limit",
			fieldType:  "custom",
			identifier: "7",
			customType: "text",
			hint:       strings.Repeat("é", models.ScreenFieldHintMaxLength+10),
			want:       strings.Repeat("é", models.ScreenFieldHintMaxLength),
		},
		{
			name:       "whitespace-only guidance clears",
			fieldType:  "system",
			identifier: "description",
			hint:       "   ",
			want:       "",
		},
		{
			name:       "unknown field kinds clear guidance",
			fieldType:  "virtual",
			identifier: "description",
			hint:       "ignored",
			want:       "",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := normalizeScreenFieldHint(tc.fieldType, tc.identifier, tc.customType, tc.hint); got != tc.want {
				t.Fatalf("normalizeScreenFieldHint(%q, %q, %q, %q) = %q, want %q",
					tc.fieldType, tc.identifier, tc.customType, tc.hint, got, tc.want)
			}
		})
	}
}

// TestReplaceScreenFieldsNormalizesHints pins the write path of the screen API:
// hints keep their guidance only for the description and free-text custom
// fields, lose their markup, and are capped by runes.
func TestReplaceScreenFieldsNormalizesHints(t *testing.T) {
	tdb := testutils.CreateTestDB(t, true)
	t.Cleanup(func() { _ = tdb.Close() })
	db := tdb.GetDatabase()

	screenID := testutils.InsertID(t, db, `INSERT INTO screens (name) VALUES ('Hint screen')`)
	newField := func(name, fieldType string) int {
		return testutils.InsertID(t, db, `
			INSERT INTO custom_field_definitions (name, field_type, description)
			VALUES (?, ?, '')
		`, name, fieldType)
	}
	textID := newField("Environment", "text")
	richID := newField("Reproduction", "richtext")
	selectID := newField("Severity", "select")
	longHint := strings.Repeat("x", models.ScreenFieldHintMaxLength+20)

	svc := NewScreenProvisioningService(db)
	fields, err := svc.ReplaceScreenFields(AuditActor{UserID: 1}, screenID, []models.ScreenField{
		{FieldType: "system", FieldIdentifier: "description", Hint: "  Steps\r\n<b>Expected</b>  "},
		{FieldType: "system", FieldIdentifier: "title", Hint: "ignored"},
		{FieldType: "custom", FieldIdentifier: strconv.Itoa(textID), Hint: "Prod or staging?"},
		{FieldType: "custom", FieldIdentifier: strconv.Itoa(richID), Hint: longHint},
		{FieldType: "custom", FieldIdentifier: strconv.Itoa(selectID), Hint: "Pick one"},
	})
	if err != nil {
		t.Fatalf("ReplaceScreenFields: %v", err)
	}

	hintByKey := map[string]string{}
	for _, field := range fields {
		hintByKey[field.FieldType+":"+field.FieldIdentifier] = field.Hint
	}
	want := map[string]string{
		"system:description":               "Steps\nExpected",
		"system:title":                     "",
		"custom:" + strconv.Itoa(textID):   "Prod or staging?",
		"custom:" + strconv.Itoa(richID):   strings.Repeat("x", models.ScreenFieldHintMaxLength),
		"custom:" + strconv.Itoa(selectID): "",
	}
	for key, expected := range want {
		if got := hintByKey[key]; got != expected {
			t.Errorf("%s hint = %q, want %q", key, got, expected)
		}
	}
}

// TestConformanceHintsUseStoredForm proves the diff compares the hint that
// would actually be stored: CRLF and surrounding whitespace never report as
// drift, and a hint on a field that cannot show one is ignored on both sides so
// repair converges.
func TestConformanceHintsUseStoredForm(t *testing.T) {
	canonical := canonicalTemplate()
	canonical.Payload.CustomFields = append(canonical.Payload.CustomFields,
		ConfigSetTplCustomField{Name: "Reproduction", FieldType: "richtext"})
	canonical.Payload.Screens[0].Fields = append(canonical.Payload.Screens[0].Fields,
		ConfigSetTplScreenField{
			FieldKind:       "custom",
			CustomFieldName: "Reproduction",
			DisplayOrder:    2,
			Hint:            "Steps\r\nExpected  ",
		})
	hintIndex := len(canonical.Payload.Screens[0].Fields) - 1

	t.Run("normalized_hint_is_not_drift", func(t *testing.T) {
		live := liveLikeCanonical(t, canonical)
		live.Payload.Screens[0].Fields[hintIndex].Hint = "Steps\nExpected"
		if drifts := DiffConformanceTemplates(canonical, live); len(drifts) != 0 {
			t.Fatalf("normalized hint reported as drift: %+v", drifts)
		}
	})

	t.Run("changed_hint_is_drift", func(t *testing.T) {
		live := liveLikeCanonical(t, canonical)
		live.Payload.Screens[0].Fields[hintIndex].Hint = "Different guidance"
		drifts := DiffConformanceTemplates(canonical, live)
		if findDrift(drifts, "screens/differing/rt screen/field/custom:reproduction") == nil {
			t.Fatalf("changed hint not reported: %+v", drifts)
		}
	})

	t.Run("ineligible_field_hint_is_ignored", func(t *testing.T) {
		// Risk Score is a number field; neither side can store its hint.
		numberHint := func(tpl *ConfigSetTemplate, hint string) {
			for i := range tpl.Payload.Screens[0].Fields {
				if tpl.Payload.Screens[0].Fields[i].CustomFieldName == "Risk Score" {
					tpl.Payload.Screens[0].Fields[i].Hint = hint
				}
			}
		}
		numberHint(canonical, "Number hint")
		live := liveLikeCanonical(t, canonical)
		numberHint(live, "")
		if drifts := DiffConformanceTemplates(canonical, live); len(drifts) != 0 {
			t.Fatalf("ineligible hint reported as drift: %+v", drifts)
		}

		// System fields other than the description are ignored the same way.
		for i := range canonical.Payload.Screens[0].Fields {
			if canonical.Payload.Screens[0].Fields[i].FieldIdentifier == "title" {
				canonical.Payload.Screens[0].Fields[i].Hint = "Title hint"
			}
		}
		if drifts := DiffConformanceTemplates(canonical, liveLikeCanonical(t, canonical)); len(drifts) != 0 {
			t.Fatalf("title hint reported as drift: %+v", drifts)
		}
	})
}

// TestConfigSetImportNormalizesScreenHints covers the import write path: the
// bundle's hints are stored in their normalized form and cleared on fields that
// cannot show one, matching the screen API.
func TestConfigSetImportNormalizesScreenHints(t *testing.T) {
	env := newConfigSetTplTestEnv(t)
	repo := repository.NewConfigurationSetRepository(env.db)
	exp := NewConfigSetExportService(env.db, repo)
	imp := NewConfigSetImportService(env.db, repo)
	ctx := context.Background()

	tpl, err := exp.Export(ctx, env.configSetID, nil)
	if err != nil {
		t.Fatalf("export: %v", err)
	}
	prefix := strings.ReplaceAll(t.Name(), "/", "_")
	screen := &tpl.Payload.Screens[0]
	// A fresh name makes the importer create the field surface instead of
	// reusing the fixture screen by name.
	screen.Name = prefix + "-Hint Screen"
	choiceName := prefix + "-Choice"
	tpl.Payload.CustomFields = append(tpl.Payload.CustomFields,
		ConfigSetTplCustomField{Name: choiceName, FieldType: "select"})
	screen.Fields = append(screen.Fields, ConfigSetTplScreenField{
		FieldKind:       "custom",
		CustomFieldName: choiceName,
		DisplayOrder:    9,
		Hint:            "Pick one",
	})
	for i := range screen.Fields {
		f := &screen.Fields[i]
		switch {
		case f.CustomFieldName == choiceName:
			// Ineligible: the hint must be cleared on import.
		case f.FieldKind == "custom":
			f.Hint = "  Prod or staging?\r\nUse the env name  "
		default:
			f.Hint = "  <b>Steps</b>\r\nExpected  "
		}
	}

	if _, _, err := imp.Import(ctx, tpl); err != nil {
		t.Fatalf("import: %v", err)
	}

	rows, err := env.db.Query(`
		SELECT sf.field_identifier, COALESCE(sf.hint, '')
		FROM screen_fields sf
		JOIN screens s ON s.id = sf.screen_id
		WHERE s.name = ?
	`, screen.Name)
	if err != nil {
		t.Fatalf("query imported hints: %v", err)
	}
	defer rows.Close()
	hints := map[string]string{}
	for rows.Next() {
		var identifier, hint string
		if err := rows.Scan(&identifier, &hint); err != nil {
			t.Fatalf("scan imported hint: %v", err)
		}
		hints[identifier] = hint
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("iterate imported hints: %v", err)
	}

	var choiceID int
	if err := env.db.QueryRow(`SELECT id FROM custom_field_definitions WHERE name = ?`, choiceName).Scan(&choiceID); err != nil {
		t.Fatalf("load imported custom field: %v", err)
	}
	if got := hints["description"]; got != "Steps\nExpected" {
		t.Errorf("description hint = %q, want %q", got, "Steps\nExpected")
	}
	if got := hints[strconv.Itoa(env.customFieldID)]; got != "Prod or staging?\nUse the env name" {
		t.Errorf("text field hint = %q", got)
	}
	if got := hints[strconv.Itoa(choiceID)]; got != "" {
		t.Errorf("select field hint = %q, want cleared", got)
	}
}
