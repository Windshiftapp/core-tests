//go:build test

package services

import (
	"strconv"
	"testing"

	"windshift/internal/models"
	"windshift/internal/testutils"
)

// Placement may only be "main" for free-text custom fields (text, multi-line
// and rich text). Everything else falls back to the sidebar, so an API client
// cannot move a picker or system field into the description column.
func TestReplaceScreenFieldsNormalizesPlacement(t *testing.T) {
	tdb := testutils.CreateTestDB(t, true)
	t.Cleanup(func() { _ = tdb.Close() })
	db := tdb.GetDatabase()

	screenID := testutils.InsertID(t, db, `
		INSERT INTO screens (name) VALUES ('Placement screen')
	`)
	newField := func(name, fieldType string) int {
		return testutils.InsertID(t, db, `
			INSERT INTO custom_field_definitions (name, field_type, description)
			VALUES (?, ?, '')
		`, name, fieldType)
	}
	richID := newField("Acceptance Criteria", "richtext")
	areaID := newField("Testing Notes", "textarea")
	textID := newField("Risk", "text")
	selectID := newField("Severity", "select")
	bogusID := newField("Bogus placement", "richtext")
	emptyID := newField("Empty placement", "textarea")

	svc := NewScreenProvisioningService(db)
	fields, err := svc.ReplaceScreenFields(AuditActor{UserID: 1}, screenID, []models.ScreenField{
		{FieldType: "custom", FieldIdentifier: strconv.Itoa(richID), FieldWidth: "full", Placement: "main"},
		{FieldType: "custom", FieldIdentifier: strconv.Itoa(areaID), FieldWidth: "full", Placement: "main"},
		{FieldType: "custom", FieldIdentifier: strconv.Itoa(textID), FieldWidth: "full", Placement: "main"},
		{FieldType: "custom", FieldIdentifier: strconv.Itoa(selectID), FieldWidth: "full", Placement: "main"},
		{FieldType: "system", FieldIdentifier: "title", FieldWidth: "full", Placement: "main"},
		{FieldType: "custom", FieldIdentifier: strconv.Itoa(bogusID), FieldWidth: "full", Placement: "bogus"},
		{FieldType: "custom", FieldIdentifier: strconv.Itoa(emptyID), FieldWidth: "full"},
	})
	if err != nil {
		t.Fatalf("ReplaceScreenFields: %v", err)
	}

	// The persisted rows, read back through getScreenFields, are authoritative.
	placementByKey := map[string]string{}
	for _, field := range fields {
		placementByKey[field.FieldType+":"+field.FieldIdentifier] = field.Placement
	}
	want := map[string]string{
		"custom:" + strconv.Itoa(richID):   models.ScreenFieldPlacementMain,    // richtext
		"custom:" + strconv.Itoa(areaID):   models.ScreenFieldPlacementMain,    // textarea
		"custom:" + strconv.Itoa(textID):   models.ScreenFieldPlacementMain,    // text is free text
		"custom:" + strconv.Itoa(selectID): models.ScreenFieldPlacementSidebar, // select is not free text
		"system:title":                     models.ScreenFieldPlacementSidebar, // system fields never qualify
		"custom:" + strconv.Itoa(bogusID):  models.ScreenFieldPlacementSidebar, // unknown value normalizes
		"custom:" + strconv.Itoa(emptyID):  models.ScreenFieldPlacementSidebar, // empty value normalizes
	}
	for key, expected := range want {
		if got := placementByKey[key]; got != expected {
			t.Errorf("%s placement = %q, want %q", key, got, expected)
		}
	}
}
