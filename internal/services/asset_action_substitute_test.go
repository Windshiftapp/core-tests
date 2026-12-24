package services

import (
	"testing"
	"time"

	"windshift/internal/models"
)

// TestAssetSubstituteVariables_DateMath pins asset placeholder resolution,
// including the today/now builtins and trailing date offsets.
func TestAssetSubstituteVariables_DateMath(t *testing.T) {
	as := &AssetActionService{}
	ctx := &models.AssetActionExecutionContext{
		Event: &models.AssetActionEvent{ActorUserID: 7},
		Variables: map[string]any{
			"asset_title":      "Laptop",
			"asset_tag":        "LAP-1",
			"old_warranty_end": "2026-05-01",
			"warranty_stamp":   time.Date(2026, 5, 1, 0, 0, 0, 0, time.UTC),
			"status_id":        3,
		},
	}

	cases := []struct{ tmpl, want string }{
		{"{{asset.title}} {{asset.tag}}", "Laptop LAP-1"},
		{"actor {{actor.id}}", "actor 7"},
		{"warranty {{old_warranty_end+1m}}", "warranty 2026-06-01"},
		{"stamp {{warranty_stamp+2w}}", "stamp 2026-05-15"},
		{"missing {{asset.nope}}", "missing {{asset.nope}}"},
		// A namespace the asset resolver does not expose stays untouched.
		{"unknown {{trigger.new_warranty_end-1d}}", "unknown {{trigger.new_warranty_end-1d}}"},
		// Unknown non-date base keeps the placeholder intact.
		{"untouched {{status_id+2d}}", "untouched {{status_id+2d}}"},
	}
	for _, c := range cases {
		t.Run(c.tmpl, func(t *testing.T) {
			got := as.substituteVariables(c.tmpl, ctx)
			if got != c.want {
				t.Fatalf("substituteVariables(%q) = %q, want %q", c.tmpl, got, c.want)
			}
		})
	}

	before := time.Now()
	today := as.substituteVariables("{{today}}", ctx)
	shifted := as.substituteVariables("{{today+1d}}", ctx)
	nowValue := as.substituteVariables("{{now}}", ctx)
	after := time.Now()

	if allowed := map[string]bool{before.Format(time.DateOnly): true, after.Format(time.DateOnly): true}; !allowed[today] {
		t.Fatalf("{{today}} = %q, want %q or %q", today, before.Format(time.DateOnly), after.Format(time.DateOnly))
	}
	if allowed := map[string]bool{
		before.AddDate(0, 0, 1).Format(time.DateOnly): true,
		after.AddDate(0, 0, 1).Format(time.DateOnly):  true,
	}; !allowed[shifted] {
		t.Fatalf("{{today+1d}} = %q, want tomorrow", shifted)
	}
	parsed, err := time.Parse(time.RFC3339, nowValue)
	if err != nil {
		t.Fatalf("{{now}} = %q, want RFC3339: %v", nowValue, err)
	}
	if parsed.Before(before.Add(-time.Minute)) || parsed.After(after.Add(time.Minute)) {
		t.Fatalf("{{now}} = %q, want a value between %s and %s", nowValue, before, after)
	}
}

// TestAssetSubstituteVariables_ExistingNamesWin keeps literal asset context
// names ahead of the date-offset and builtin syntax.
func TestAssetSubstituteVariables_ExistingNamesWin(t *testing.T) {
	as := &AssetActionService{}
	ctx := &models.AssetActionExecutionContext{
		Event: &models.AssetActionEvent{ActorUserID: 7},
		Variables: map[string]any{
			"metric":    "2026-03-04",
			"metric-2d": "release",
			"today":     "2020-01-01",
		},
	}

	cases := []struct{ tmpl, want string }{
		{"tag {{metric-2d}}", "tag release"},
		{"day {{today}}", "day 2020-01-01"},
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
