//go:build test

package services

import (
	"encoding/json"
	"strings"
	"testing"

	"windshift/internal/models"
)

func TestActionConditionReferenceValues(t *testing.T) {
	t.Parallel()
	service := &ActionService{}
	for _, tc := range []struct {
		name, field, operator, operand string
		value                          any
		want                           bool
	}{
		{"stored object", "custom_field_5", "eq", "7", map[string]any{"id": float64(7), "name": "Alex"}, true},
		{"not a substring", "custom_field_5", "contains", "2", []any{float64(12)}, false},
		{"exact option", "custom_field_5", "contains", "2", []any{float64(2), float64(12)}, true},
		{"empty list", "custom_field_5", "is_empty", "", []any{}, true},
		{"unselected option", "custom_field_5", "not_contains", "4", []any{"42"}, true},
		{"ordinary text", "title", "contains", "2", "12", true},
		{"calendar day", "due_date", "eq", "2026-12-17", "2026-12-17T00:00:00Z", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			config, err := json.Marshal(models.ConditionNodeConfig{FieldName: tc.field, Operator: tc.operator, Value: tc.operand})
			if err != nil {
				t.Fatal(err)
			}
			ctx := &models.ExecutionContext{Variables: map[string]any{tc.field: tc.value}}
			step := &models.StepResult{}
			if err := service.executeCondition(&models.ActionNode{NodeConfig: string(config)}, ctx, step); err != nil {
				t.Fatal(err)
			}
			if got := step.Output["condition_result"]; got != tc.want {
				t.Fatalf("result = %v; want %t", got, tc.want)
			}
		})
	}
}

func TestActionConditionMilestoneMembership(t *testing.T) {
	t.Parallel()
	service := &ActionService{}
	for _, tc := range []struct {
		operator, operand string
		want              bool
	}{
		{"contains", "2", false},
		{"not_contains", "2", true},
		{"contains", "12", true},
		{"eq", "12,17", true},
	} {
		cfg := models.ConditionNodeConfig{FieldName: "parent.milestone_ids", Operator: tc.operator, Value: tc.operand}
		if got := service.evaluateFieldCondition("12,17", cfg); got != tc.want {
			t.Errorf("%s %s = %v, want %v", tc.operator, tc.operand, got, tc.want)
		}
	}
}

func TestSetFieldReferenceDoesNotBypassActorCheck(t *testing.T) {
	t.Parallel()
	service := &ActionService{}
	ctx := &models.ExecutionContext{Event: &models.ActionEvent{WorkspaceID: 3, ItemID: 4}}
	node := &models.ActionNode{NodeConfig: `{"field_name":"priority_id","value":"2","value_display_name":"High"}`}
	err := service.executeSetField(node, ctx, &models.StepResult{})
	if err == nil || !strings.Contains(err.Error(), "requires an identified actor") {
		t.Fatalf("expected unidentified actor denial, got %v", err)
	}
}
