//go:build test

package services

import "testing"

func TestUserIsConditionMatchesOnlyOneReferencedUser(t *testing.T) {
	t.Parallel()
	service := NewConditionService(nil, nil, nil)
	condition := conditionRow{
		ConditionType: "user_is",
		Config:        `{"source":"custom_field","field_id":42}`,
	}
	for _, tc := range []struct {
		name  string
		value any
		want  bool
	}{
		{"picker reference", map[string]any{"id": float64(7), "name": "Jan"}, true},
		{"legacy numeric ID", float64(7), true},
		{"string ID", "7", true},
		{"another user with the same name", map[string]any{"id": 9, "name": "Jan"}, false},
		{"display name only", map[string]any{"name": "7"}, false},
		{"multiple users", []any{7, 9}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			item := map[string]any{"custom_fields": map[string]any{"42": tc.value}}
			got, err := service.evaluateCondition(t.Context(), condition, 7, item)
			if err != nil || got != tc.want {
				t.Fatalf("allowed = %v, error = %v; want %v, nil", got, err, tc.want)
			}
		})
	}
}
