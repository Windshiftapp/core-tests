//go:build test

package cql

import (
	"strings"
	"testing"
)

// TestItemCompletionFieldsCompileForEveryOperator is the query-side contract
// for the shared filter picker: every field and operator the catalog offers
// must parse and compile. A catalog entry that the generator cannot resolve is
// a drift bug, not a picker problem.
func TestItemCompletionFieldsCompileForEveryOperator(t *testing.T) {
	for _, field := range ItemCompletionFields() {
		for _, operator := range field.Operators {
			t.Run(field.Name+"/"+operator, func(t *testing.T) {
				query := completionQuery(field, operator)
				ast, err := parseQL(t, query)
				if err != nil {
					t.Fatalf("parse %q: %v", query, err)
				}
				if _, _, err := NewSQLGenerator(nil, nil, "sqlite").GenerateSQL(ast); err != nil {
					t.Fatalf("generate %q: %v", query, err)
				}
			})
		}
	}
}

func completionQuery(field CompletionField, operator string) string {
	switch operator {
	case "IS NULL", "IS NOT NULL":
		return field.Name + " " + operator
	case "IN", "NOT IN":
		return field.Name + " " + operator + " (" + completionLiteral(field, operator) + ", " + completionLiteral(field, operator) + ")"
	default:
		return field.Name + " " + operator + " " + completionLiteral(field, operator)
	}
}

func completionLiteral(field CompletionField, operator string) string {
	// Contains always matches text; a numeric sample would test the wrong path.
	if operator == "~" {
		return `"sample"`
	}
	// Item keys compare numerically, so ordered operators need a KEY-NUMBER sample.
	if field.Name == "key" {
		return `"PROJ-1"`
	}
	switch field.ValueType {
	case "number", "boolean":
		return "1"
	case "date":
		return `"2026-01-02"`
	default:
		// Text operators such as ~ must accept the sample too.
		return `"` + strings.ReplaceAll(field.Name, `"`, "") + `"`
	}
}

// Ordered comparisons describe values, not entity references. ID fields must
// not advertise >/< just because their storage type is numeric.
func TestItemCompletionFieldsKeepOrderedOperatorsForValues(t *testing.T) {
	ordered := []string{"<", "<=", ">", ">="}
	referenceFields := map[string]bool{
		"id": true, "workspaceId": true, "statusId": true, "priorityId": true,
		"assignee": true, "team": true, "creator": true, "reporter": true,
		"milestoneId": true, "iterationId": true, "projectId": true,
		"itemTypeId": true, "requestTypeId": true, "customerOrganisationId": true,
		"parent": true,
	}

	byName := make(map[string]CompletionField)
	for _, field := range ItemCompletionFields() {
		byName[field.Name] = field
	}
	for name := range referenceFields {
		field, ok := byName[name]
		if !ok {
			t.Fatalf("reference field %q is missing from the catalog", name)
		}
		for _, operator := range ordered {
			if contains(field.Operators, operator) {
				t.Errorf("reference field %q offers ordered operator %q", name, operator)
			}
		}
	}
	for _, name := range []string{"rank", "dueDate", "startDate", "endDate", "createdAt", "slaDeadline", "key"} {
		field, ok := byName[name]
		if !ok {
			t.Fatalf("value field %q is missing from the catalog", name)
		}
		if !contains(field.Operators, ">") {
			t.Errorf("value field %q should offer ordered comparisons: %v", name, field.Operators)
		}
	}
}

func contains(values []string, want string) bool {
	for _, value := range values {
		if value == want {
			return true
		}
	}
	return false
}

// TestItemCompletionFieldsRejectUnadvertisedOperators is the reverse contract:
// an operator the picker does not offer for a field must not compile either, so
// raw QL cannot quietly run a predicate the UI would never build (for example
// `id > 100` when `id` is equality-only).
func TestItemCompletionFieldsRejectUnadvertisedOperators(t *testing.T) {
	allOperators := []string{
		"=", "!=", "<>", "<", "<=", ">", ">=", "~", "IN", "NOT IN", "IS NULL", "IS NOT NULL",
	}
	for _, field := range ItemCompletionFields() {
		for _, operator := range allOperators {
			if contains(field.Operators, normalizeOperator(operator)) {
				continue
			}
			t.Run(field.Name+"/reject "+operator, func(t *testing.T) {
				query := completionQuery(field, operator)
				ast, err := parseQL(t, query)
				if err != nil {
					// A parse rejection is still a rejection.
					return
				}
				if _, _, err := NewSQLGenerator(nil, nil, "sqlite").GenerateSQL(ast); err == nil {
					t.Fatalf("generate %q succeeded, want rejection", query)
				}
			})
		}
	}
}

// TestCustomFieldOperatorsFollowTheirDeclaredType pins the custom-field half of
// the same contract: the picker derives operators from the field type, so the
// generator must reject operators that type does not support.
func TestCustomFieldOperatorsFollowTheirDeclaredType(t *testing.T) {
	cases := []struct {
		fieldType string
		query     string
		wantError bool
	}{
		{fieldType: "number", query: `cf_field > 1`},
		{fieldType: "number", query: `cf_field ~ "1"`, wantError: true},
		{fieldType: "date", query: `cf_field < "2026-01-02"`},
		{fieldType: "date", query: `cf_field ~ "2026"`, wantError: true},
		{fieldType: "text", query: `cf_field ~ "todo"`},
		{fieldType: "checkbox", query: `cf_field = true`},
		{fieldType: "checkbox", query: `cf_field ~ "x"`, wantError: true},
	}
	for _, tc := range cases {
		t.Run(tc.fieldType+"/"+tc.query, func(t *testing.T) {
			cfMap := CustomFieldMap{
				"field": {ID: 1, Kind: ClassifyCustomFieldKind(tc.fieldType), FieldType: tc.fieldType},
			}
			ast, err := parseQL(t, tc.query)
			if err != nil {
				t.Fatalf("parse %q: %v", tc.query, err)
			}
			_, _, err = NewSQLGenerator(map[string]int{}, cfMap, "sqlite").GenerateSQL(ast)
			if tc.wantError && err == nil {
				t.Fatalf("generate %q succeeded, want rejection", tc.query)
			}
			if !tc.wantError && err != nil {
				t.Fatalf("generate %q: %v", tc.query, err)
			}
		})
	}
}

func normalizeOperator(operator string) string {
	if operator == "<>" {
		return "!="
	}
	return operator
}
