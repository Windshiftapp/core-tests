//go:build test

package services

import (
	"encoding/json"
	"testing"

	"windshift/internal/models"
)

// TestValidateConditionInputUserIs pins the user_is validator: any user FieldRef
// source is accepted, and custom-field references must carry a field id.
func TestValidateConditionInputUserIs(t *testing.T) {
	t.Parallel()

	validate := func(config map[string]any) error {
		t.Helper()
		raw, err := json.Marshal(config)
		if err != nil {
			t.Fatalf("marshal config: %v", err)
		}
		return validateConditionInput(models.Condition{
			ConditionType: models.ConditionTypeUserIs,
			Mode:          models.ConditionModeCondition,
			Config:        raw,
		})
	}

	for _, source := range []string{"creator", "assignee", "current_user"} {
		if err := validate(map[string]any{"source": source}); err != nil {
			t.Errorf("source %q rejected: %v", source, err)
		}
	}
	if err := validate(map[string]any{"source": "custom_field", "field_id": 5}); err != nil {
		t.Errorf("custom_field with field_id rejected: %v", err)
	}
	if err := validate(map[string]any{"source": "custom_field"}); err == nil {
		t.Error("custom_field without field_id accepted")
	}
	if err := validate(map[string]any{"source": "bogus"}); err == nil {
		t.Error("invalid source accepted")
	}
}
