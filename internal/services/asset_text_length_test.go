//go:build test

package services

import (
	"errors"
	"strings"
	"testing"

	"windshift/internal/models"
)

func TestAssetCustomFieldTextLength(t *testing.T) {
	t.Parallel()
	fields := []models.AssetTypeField{{CustomFieldID: 7, FieldName: "Notes", FieldType: "textarea", Options: `{"max_length":3}`}}
	values := map[string]any{"notes": "é\n😀"}
	if err := validateCustomFieldsSchemaCore(fields, values, CustomFieldsValidationOpts{}); err != nil || values["notes"] != "é\n😀" {
		t.Fatalf("at limit: values = %v, err = %v", values, err)
	}
	err := validateCustomFieldsSchemaCore(fields, map[string]any{"7": "é\n😀x"}, CustomFieldsValidationOpts{})
	var invalid *AssetValidationError
	if !errors.As(err, &invalid) || !strings.Contains(invalid.Msg, "3 characters") {
		t.Fatalf("expected a 3-character limit error, got %v", err)
	}
}
