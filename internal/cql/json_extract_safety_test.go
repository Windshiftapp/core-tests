package cql

import (
	"strings"
	"testing"
)

// SQLite has no bind point in a JSON path, so a custom-field name reaches SQL
// by interpolation. Names that fail validCustomFieldNameRegex must fail closed
// (WI-2084).
func TestSQLGeneratorJSONExtractFailsClosedOnUnsafeName(t *testing.T) {
	gen := NewSQLGenerator(nil, nil, "sqlite")

	expr, args := gen.jsonExtract("i.custom_field_values", `evil" ->> '$."x`)
	if expr != "NULL" || len(args) != 0 {
		t.Fatalf("jsonExtract unsafe name = (%q, %#v), want NULL with no args", expr, args)
	}
}

func TestSQLGeneratorExtractCustomFieldScalarFailsClosedOnUnsafeName(t *testing.T) {
	gen := NewSQLGenerator(nil, nil, "sqlite")

	expr, args := gen.extractCustomFieldScalar("i.custom_field_values", `evil' OR '1'='1`)
	if expr != "NULL" || len(args) != 0 {
		t.Fatalf("extractCustomFieldScalar unsafe name = (%q, %#v), want NULL with no args", expr, args)
	}
}

func TestSQLGeneratorRejectsUnsafeBareCustomFieldName(t *testing.T) {
	gen := NewSQLGenerator(nil, CustomFieldMap{`bad"name`: {ID: 1}}, "sqlite")

	_, _, err := gen.mapItemFieldName(`bad"name`)
	if err == nil || !strings.Contains(err.Error(), "invalid custom field name") {
		t.Fatalf("mapItemFieldName unsafe bare name error = %v, want invalid custom field name", err)
	}
	_, _, err = gen.mapAssetFieldName(`bad"name`)
	if err == nil || !strings.Contains(err.Error(), "invalid custom field name") {
		t.Fatalf("mapAssetFieldName unsafe bare name error = %v, want invalid custom field name", err)
	}
}

func TestSQLGeneratorJSONExtractKeepsValidNamePath(t *testing.T) {
	gen := NewSQLGenerator(nil, nil, "sqlite")

	expr, args := gen.jsonExtract("i.custom_field_values", "My Field")
	if len(args) != 0 || !strings.Contains(expr, `$."My Field"`) {
		t.Fatalf("jsonExtract valid name = (%q, %#v), want interpolated JSON path", expr, args)
	}
}
