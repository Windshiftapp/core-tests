//go:build test

package services

import (
	"strings"
	"testing"
	"unicode/utf8"

	"windshift/internal/models"
)

// The inactivity mark key is a canonical form of the trigger config: it must
// survive whitespace/key-order re-serialization but change with real config.
func TestInactivityTriggerKeyIsFormattingIndependent(t *testing.T) {
	trigger := models.ActionTrigger{
		TriggerType:   models.ActionTriggerItemInactive,
		TriggerConfig: `{"inactive_hours": 24}`,
	}
	key := inactivityTriggerKey(trigger)
	if strings.ContainsRune(key, 0) {
		t.Fatalf("trigger key contains a NUL byte: %q", key)
	}
	if !utf8.ValidString(key) {
		t.Fatalf("trigger key is not valid UTF-8: %q", key)
	}
	if key != inactivityTriggerKey(trigger) {
		t.Fatal("the same trigger produced a different key")
	}

	// The editor parses and re-serializes the config on save; the key must not
	// change when only the formatting does.
	reformatted := trigger
	reformatted.TriggerConfig = `{"item_type_id":null,"inactive_hours":24}`
	if key != inactivityTriggerKey(reformatted) {
		t.Fatalf("re-serialized config changed the key: %q vs %q", key, inactivityTriggerKey(reformatted))
	}

	other := trigger
	other.TriggerConfig = `{"inactive_hours":48}`
	if key == inactivityTriggerKey(other) {
		t.Fatal("a genuine threshold change produced the same key")
	}
}
