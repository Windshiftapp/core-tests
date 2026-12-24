//go:build test

package cql

import (
	"slices"
	"strings"
	"testing"
)

func TestItemScheduleDateFilters(t *testing.T) {
	fields := ItemCompletionFields()
	for _, tc := range []struct{ name, column, dashed string }{
		{"startDate", "start_date", "start-date"},
		{"endDate", "end_date", "end-date"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			i := slices.IndexFunc(fields, func(f CompletionField) bool { return f.Name == tc.name })
			if i < 0 {
				t.Errorf("missing %s in item field catalog", tc.name)
			} else {
				field := fields[i]
				if field.ValueType != "date" || !slices.Contains(field.Operators, ">=") ||
					!slices.Contains(field.Operators, "IS NULL") ||
					!slices.Contains(field.Aliases, tc.column) || !slices.Contains(field.Aliases, tc.dashed) {
					t.Errorf("unexpected schedule date metadata: %+v", field)
				}
			}
			for _, id := range []string{"`" + tc.name + "`", tc.column, tc.dashed} {
				ast, err := parseQL(t, id+` >= "2026-11-30" OR `+id+` IS NULL`)
				if err != nil {
					t.Fatal(err)
				}
				clause, args, err := NewSQLGenerator(nil, nil, "sqlite").GenerateSQL(ast)
				if err != nil {
					t.Error(err)
					continue
				}
				if !strings.Contains(clause, "i."+tc.column+" >= ?") || !strings.Contains(clause, "i."+tc.column+" IS NULL") ||
					len(args) != 1 || args[0] != "2026-11-30" {
					t.Errorf("%s: got SQL %q, args %v", id, clause, args)
				}
			}
		})
	}
}

func TestItemCompletionFieldsDescribeMilestoneValueHelp(t *testing.T) {
	fields := ItemCompletionFields()
	index := slices.IndexFunc(fields, func(field CompletionField) bool {
		return field.Name == "milestone"
	})
	if index < 0 {
		t.Fatal("milestone completion field is missing")
	}

	field := fields[index]
	if field.ValueType != "string" || field.ValueSource != CompletionValuesMilestones {
		t.Fatalf("milestone completion = %#v", field)
	}
	for _, operator := range []string{"=", "!=", "~", "IN", "NOT IN"} {
		if !slices.Contains(field.Operators, operator) {
			t.Errorf("milestone operators %v do not contain %q", field.Operators, operator)
		}
	}
}

func TestItemCompletionFieldsReturnsIndependentCopies(t *testing.T) {
	first := ItemCompletionFields()
	first[0].Aliases = append(first[0].Aliases, "changed")
	first[0].Operators[0] = "changed"

	second := ItemCompletionFields()
	if slices.Contains(second[0].Aliases, "changed") || second[0].Operators[0] == "changed" {
		t.Fatalf("catalog mutation leaked into a later call: %#v", second[0])
	}
}

// WI-2269: richtext fields are Markdown strings, so they expose the same
// completion operators as text/textarea.
func TestCustomFieldCompletionTreatsRichTextAsString(t *testing.T) {
	valueType, operators := CustomFieldCompletion("richtext")
	if valueType != "string" {
		t.Fatalf("richtext value type = %q, want string", valueType)
	}
	_, want := CustomFieldCompletion("textarea")
	if !slices.Equal(operators, want) {
		t.Fatalf("richtext operators = %v, want the textarea set %v", operators, want)
	}
}
