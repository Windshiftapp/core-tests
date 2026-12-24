package services

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"windshift/internal/itemevents"
	"windshift/internal/models"
)

// TestSubstituteVariables_SCMNamespace pins the variable substitution
// contract the create_milestone action depends on: keys like "ref.short"
// arrive on the event in NewValues, get re-keyed to "new_ref.short" by
// the event init code, and must resolve when templates reference them as
// {{ref.short}}. Mirrors the same shape for repo.* and commits.*.
//
// Uses a zero-value ActionService because substituteVariables only reads
// from the passed ExecutionContext; no service-level deps are touched.
func TestSubstituteVariables_SCMNamespace(t *testing.T) {
	as := &ActionService{}
	ctx := &models.ExecutionContext{Variables: map[string]interface{}{
		"new_ref.name":         "v2.0",
		"new_ref.short":        "2.0",
		"new_ref.sha":          "abc123",
		"new_ref.type":         "tag",
		"new_ref.prev_name":    "v1.9",
		"new_repo.owner":       "octo",
		"new_repo.name":        "demo",
		"new_repo.full_name":   "octo/demo",
		"new_commits.count":    3,
		"new_commits.last_sha": "deadbeef",
	}}

	cases := []struct {
		tmpl, want string
	}{
		{"Release {{ref.short}}", "Release 2.0"},
		{"Tag {{ref.name}} (prev {{ref.prev_name}})", "Tag v2.0 (prev v1.9)"},
		{"sha={{ref.sha}} type={{ref.type}}", "sha=abc123 type=tag"},
		{"repo {{repo.full_name}}", "repo octo/demo"},
		{"shipped {{commits.count}}", "shipped 3"},
		{"head {{commits.last_sha}}", "head deadbeef"},
		// Unknown sub-key leaves the placeholder intact (existing contract).
		{"unknown {{ref.bogus}}", "unknown {{ref.bogus}}"},
		// Unknown top-level namespace also leaves the placeholder intact.
		{"unknown {{somethingelse.x}}", "unknown {{somethingelse.x}}"},
	}
	for _, c := range cases {
		t.Run(c.tmpl, func(t *testing.T) {
			got := as.substituteVariables(c.tmpl, ctx)
			if got != c.want {
				t.Fatalf("substituteVariables(%q) = %q, want %q", c.tmpl, got, c.want)
			}
		})
	}
}

// TestSubstituteVariables_SCMNamespace_ExistingCasesStillWork is a thin
// guard against accidentally regressing the older namespaces when
// adding ref/repo/commits handling.
func TestSubstituteVariables_SCMNamespace_ExistingCasesStillWork(t *testing.T) {
	as := &ActionService{}
	ctx := &models.ExecutionContext{Variables: map[string]interface{}{
		"new_status_id": 42,
		"old_status_id": 17,
		"workspace_id":  9,
	}}
	cases := map[string]string{
		"to {{item.status_id}}":       "to 42",
		"from {{old.status_id}}":      "from 17",
		"ws {{trigger.workspace_id}}": "ws 9",
	}
	for tmpl, want := range cases {
		t.Run(tmpl, func(t *testing.T) {
			got := as.substituteVariables(tmpl, ctx)
			if got != want {
				t.Fatalf("substituteVariables(%q) = %q, want %q", tmpl, got, want)
			}
		})
	}
}

// TestSubstituteVariables_DateMath pins the date-placeholder contract:
// {{today}} and {{now}} resolve in the system time zone, and any date value
// accepts a trailing [+-]<count><unit> offset (h, d, w, m, y).
func TestSubstituteVariables_DateMath(t *testing.T) {
	as := &ActionService{}
	ctx := &models.ExecutionContext{Variables: map[string]interface{}{
		"old_due_date":   "2026-03-04",
		"due_date":       "2026-03-04",
		"due_timestamp":  time.Date(2026, 3, 4, 9, 30, 0, 0, time.UTC),
		"midnight_stamp": time.Date(2026, 3, 4, 0, 0, 0, 0, time.UTC),
		"status_id":      42,
		"build-2d":       "literal-key",
		"new_end_date":   "2026-12-31",
	}}

	cases := []struct{ tmpl, want string }{
		{"due {{old.due_date+2d}}", "due 2026-03-06"},
		{"due {{old.due_date-1w}}", "due 2026-02-25"},
		{"due {{due_date+1m}}", "due 2026-04-04"},
		// Hour offsets on a calendar date keep the hours; a whole day stays a date.
		{"due {{due_date+4h}}", "due 2026-03-04T04:00:00Z"},
		{"due {{due_date+24h}}", "due 2026-03-05"},
		{"due {{old.due_date+1y}}", "due 2027-03-04"},
		{"ts {{due_timestamp+2h}}", "ts 2026-03-04T11:30:00Z"},
		{"stamp {{midnight_stamp}}", "stamp 2026-03-04"},
		{"end {{trigger.new_end_date+1d}}", "end 2027-01-01"},
		{"exact {{build-2d}}", "exact literal-key"},
		// Non-date values and unknown bases keep the placeholder intact.
		{"untouched {{status_id+2d}}", "untouched {{status_id+2d}}"},
		{"unknown {{old.missing+2d}}", "unknown {{old.missing+2d}}"},
	}
	for _, c := range cases {
		t.Run(c.tmpl, func(t *testing.T) {
			got := as.substituteVariables(c.tmpl, ctx)
			if got != c.want {
				t.Fatalf("substituteVariables(%q) = %q, want %q", c.tmpl, got, c.want)
			}
		})
	}
}

func TestSubstituteVariables_TodayAndNow(t *testing.T) {
	as := &ActionService{}
	ctx := &models.ExecutionContext{Variables: map[string]interface{}{}}

	before := time.Now()
	today := as.substituteVariables("{{today}}", ctx)
	shifted := as.substituteVariables("{{today+2d}}", ctx)
	nowValue := as.substituteVariables("{{now}}", ctx)
	after := time.Now()

	allowed := map[string]bool{
		before.Format(time.DateOnly): true,
		after.Format(time.DateOnly):  true,
	}
	if !allowed[today] {
		t.Fatalf("{{today}} = %q, want %q or %q", today, before.Format(time.DateOnly), after.Format(time.DateOnly))
	}

	allowedShifted := map[string]bool{
		before.AddDate(0, 0, 2).Format(time.DateOnly): true,
		after.AddDate(0, 0, 2).Format(time.DateOnly):  true,
	}
	if !allowedShifted[shifted] {
		t.Fatalf("{{today+2d}} = %q, want %q or %q", shifted,
			before.AddDate(0, 0, 2).Format(time.DateOnly), after.AddDate(0, 0, 2).Format(time.DateOnly))
	}

	parsed, err := time.Parse(time.RFC3339, nowValue)
	if err != nil {
		t.Fatalf("{{now}} = %q, want RFC3339: %v", nowValue, err)
	}
	if parsed.Before(before.Add(-time.Minute)) || parsed.After(after.Add(time.Minute)) {
		t.Fatalf("{{now}} = %q, want a value between %s and %s", nowValue, before, after)
	}
}

// TestSubstituteVariables_DateMathNilContext keeps the existing contract that
// templates without a context stay untouched, builtins included.
func TestSubstituteVariables_DateMathNilContext(t *testing.T) {
	as := &ActionService{}
	if got := as.substituteVariables("{{today+2d}}", nil); got != "{{today+2d}}" {
		t.Fatalf("substituteVariables with nil context = %q, want unchanged", got)
	}
}

// TestSubstituteVariables_ExistingNamesWin keeps literal context names ahead of
// the new syntax: a key that looks like an offset, and an output named today or
// now, must not be reinterpreted.
func TestSubstituteVariables_ExistingNamesWin(t *testing.T) {
	as := &ActionService{}
	ctx := &models.ExecutionContext{Variables: map[string]interface{}{
		"build":    "2026-03-04",
		"build-2d": "release",
		"today":    "2020-01-01",
		"now":      "2020-01-01T08:00:00Z",
		"nested":   map[string]any{"build-2d": "nested-release"},
	}}

	cases := []struct{ tmpl, want string }{
		{"tag {{build-2d}}", "tag release"},
		{"tag {{nested.build-2d}}", "tag nested-release"},
		{"day {{today}}", "day 2020-01-01"},
		{"stamp {{now}}", "stamp 2020-01-01T08:00:00Z"},
		// The offset still applies to the shadowing value when it is a date.
		{"shifted {{today+1d}}", "shifted 2020-01-02"},
	}
	for _, c := range cases {
		t.Run(c.tmpl, func(t *testing.T) {
			got := as.substituteVariables(c.tmpl, ctx)
			if got != c.want {
				t.Fatalf("substituteVariables(%q) = %q, want %q", c.tmpl, got, c.want)
			}
		})
	}
}

// TestSubstituteVariables_SerializedItemDates covers the production date path:
// item.updated payloads travel through durable storage, where time.Time dates
// become RFC3339 strings, and set_field/date validation needs YYYY-MM-DD.
func TestSubstituteVariables_SerializedItemDates(t *testing.T) {
	payload, err := json.Marshal(itemevents.UpdatedV1{
		Item: itemevents.ItemSnapshot{ID: 12, WorkspaceID: 3},
		Changes: []itemevents.FieldChange{
			{
				Field:    "due_date",
				OldValue: time.Date(2030, time.January, 10, 0, 0, 0, 0, time.UTC),
				NewValue: time.Date(2030, time.February, 1, 0, 0, 0, 0, time.UTC),
			},
			{
				Field:    "title",
				OldValue: "before",
				NewValue: "after",
			},
		},
	})
	if err != nil {
		t.Fatalf("marshal item.updated payload: %v", err)
	}
	var decoded itemevents.UpdatedV1
	if err := json.Unmarshal(payload, &decoded); err != nil {
		t.Fatalf("unmarshal item.updated payload: %v", err)
	}

	oldValues, newValues := changedValues(decoded.Changes)
	if got, ok := oldValues["due_date"].(string); !ok || !strings.Contains(got, "T") {
		t.Fatalf("serialized old due_date = %#v, want an RFC3339 string", oldValues["due_date"])
	}

	ctx := &models.ExecutionContext{Variables: map[string]interface{}{}}
	applyActionEventValues(ctx, &models.ActionEvent{OldValues: oldValues, NewValues: newValues})

	as := &ActionService{}
	cases := []struct{ tmpl, want string }{
		{"old {{old.due_date}}", "old 2030-01-10"},
		{"old {{old.due_date+2d}}", "old 2030-01-12"},
		{"new {{trigger.new_due_date}}", "new 2030-02-01"},
		{"new {{trigger.new_due_date-1w}}", "new 2030-01-25"},
		{"unchanged {{old.title}}", "unchanged before"},
	}
	for _, c := range cases {
		t.Run(c.tmpl, func(t *testing.T) {
			got := as.substituteVariables(c.tmpl, ctx)
			if got != c.want {
				t.Fatalf("substituteVariables(%q) = %q, want %q", c.tmpl, got, c.want)
			}
		})
	}
}
