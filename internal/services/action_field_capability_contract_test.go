//go:build test

package services

import (
	"strings"
	"testing"
)

// TestParseActionSetFieldValueAcceptsSupportedTargets is the mutation-side
// contract for the shared field picker. Every target the Set Field editor
// offers resolves to one of these keys (status and milestones dispatch before
// the parser), so a new picker entry must add parser support too.
func TestParseActionSetFieldValueAcceptsSupportedTargets(t *testing.T) {
	tests := []struct {
		field string
		value string
	}{
		{field: "title", value: "Updated title"},
		{field: "description", value: "Updated description"},
		{field: "priority_id", value: "7"},
		{field: "iteration_id", value: "8"},
		{field: "project_id", value: "9"},
		{field: "time_project_id", value: "10"},
		{field: "assignee_id", value: "11"},
		{field: "creator_id", value: "12"},
		{field: "parent_id", value: "13"},
		{field: "related_work_item_id", value: "14"},
		{field: "due_date", value: "2026-01-02"},
		{field: "start_date", value: "2026-01-03"},
		{field: "end_date", value: "2026-01-04"},
		{field: "story_points", value: "3.5"},
		{field: "estimate_minutes", value: "30"},
		{field: "inherit_project", value: "true"},
		{field: "is_task", value: "false"},
	}
	for _, tt := range tests {
		t.Run(tt.field, func(t *testing.T) {
			if _, err := parseActionSetFieldValue(tt.field, tt.value); err != nil {
				t.Fatalf("parseActionSetFieldValue(%q) error = %v", tt.field, err)
			}
		})
	}
}

// Read-only, computed, and dedicated-workflow fields must not be offered as
// Set Field targets. The frontend catalog keeps their write capability empty;
// this asserts the executor also refuses them if a stale config slips through.
func TestParseActionSetFieldValueRejectsReadOnlyAndDedicatedTargets(t *testing.T) {
	tests := []struct {
		field string
		want  string
	}{
		{field: "item_type_id", want: "item type change workflow"},
		{field: "custom_field_values", want: "custom_field target"},
		{field: "frac_index", want: "reorder workflow"},
		{field: "status_id", want: "workflow transition"},
		{field: "key", want: "not a supported item field"},
		{field: "created_at", want: "not a supported item field"},
		{field: "updated_at", want: "not a supported item field"},
		{field: "time_in_status", want: "not a supported item field"},
		{field: "sla", want: "not a supported item field"},
		{field: "labels", want: "not a supported item field"},
		{field: "team_id", want: "not a supported item field"},
	}
	for _, tt := range tests {
		t.Run(tt.field, func(t *testing.T) {
			if _, err := parseActionSetFieldValue(tt.field, "1"); err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("parseActionSetFieldValue(%q) error = %v, want %q", tt.field, err, tt.want)
			}
		})
	}
}
