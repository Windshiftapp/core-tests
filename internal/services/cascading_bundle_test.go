//go:build test

package services

import (
	"encoding/json"
	"testing"
)

func TestCascadingBundlePreservesChildWithSameDisplayPathAsParent(t *testing.T) {
	t.Parallel()
	raw := `{"next_id":4,"items":[{"id":1,"label":"Sales › EU"},{"id":2,"label":"Sales"},{"id":3,"label":"EU","parent_id":2}]}`
	options, validationErr := normalizeSelectOptions(raw, "cascading_select")
	if validationErr != nil {
		t.Fatal(validationErr)
	}
	def := customFieldDef{FieldType: "cascading_select", Options: options}
	value, err := encodeChoiceFieldValue(def, 3)
	if err != nil {
		t.Fatal(err)
	}
	wire, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	var decoded any
	if err := json.Unmarshal(wire, &decoded); err != nil {
		t.Fatal(err)
	}
	def.Options = `{"next_id":45,"items":[{"id":41,"label":"Sales › EU"},{"id":42,"label":"Sales"},{"id":43,"label":"EU","parent_id":42},{"id":44,"label":"EU","parent_id":41}]}`
	got, err := decodeChoiceFieldValue(def, decoded)
	if err != nil {
		t.Fatal(err)
	}
	if got != 43 {
		t.Fatalf("child id 3 exported as %s and reimported as id %v, want 43", wire, got)
	}
	if parent, err := decodeChoiceFieldValue(def, "Sales › EU"); err != nil || parent != 41 {
		t.Fatalf("top-level option resolved to %v, %v", parent, err)
	}
	if _, err := decodeChoiceFieldValue(def, map[string]any{"parent": "Missing", "child": "EU"}); err == nil {
		t.Fatal("missing parent matched a child from another branch")
	}
}
