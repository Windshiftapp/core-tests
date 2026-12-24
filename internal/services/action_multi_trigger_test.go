//go:build test

package services

import (
	"testing"

	"windshift/internal/models"
)

// An action with multiple triggers fires when any one of them matches, and
// matchTrigger reports which ordered trigger matched so execution history can
// identify it.
func TestMultipleTriggersMatchWithOrSemantics(t *testing.T) {
	service := &ActionService{}
	action := &models.Action{
		ID:          7,
		TriggerType: models.ActionTriggerStatusTransition,
		Triggers: []models.ActionTrigger{
			{Position: 0, TriggerType: models.ActionTriggerStatusTransition, TriggerConfig: `{"to_status_id": 5}`},
			{Position: 1, TriggerType: models.ActionTriggerItemCreated, TriggerConfig: `{"item_type_id": 2}`},
			{Position: 2, TriggerType: models.ActionTriggerCommentCreated, TriggerConfig: `{"from_customer": true}`},
		},
	}

	tests := []struct {
		name           string
		event          *models.ActionEvent
		wantMatch      bool
		wantPosition   int
		wantTriggerTyp models.ActionTriggerType
	}{
		{
			name:           "first trigger matches",
			event:          &models.ActionEvent{EventType: models.ActionTriggerStatusTransition, ItemID: 9, NewValues: map[string]any{"status_id": 5}},
			wantMatch:      true,
			wantPosition:   0,
			wantTriggerTyp: models.ActionTriggerStatusTransition,
		},
		{
			name:           "third trigger matches",
			event:          &models.ActionEvent{EventType: models.ActionTriggerCommentCreated, ItemID: 9, NewValues: map[string]any{"comment_from_customer": true}},
			wantMatch:      true,
			wantPosition:   2,
			wantTriggerTyp: models.ActionTriggerCommentCreated,
		},
		{
			name:      "no trigger type matches",
			event:     &models.ActionEvent{EventType: models.ActionTriggerSCMPRMerged, ItemID: 9, NewValues: map[string]any{}},
			wantMatch: false,
		},
		{
			name:      "matching type with non-matching filter",
			event:     &models.ActionEvent{EventType: models.ActionTriggerCommentCreated, ItemID: 9, NewValues: map[string]any{"comment_from_customer": false}},
			wantMatch: false,
		},
		{
			name:      "targeted event for another action",
			event:     &models.ActionEvent{EventType: models.ActionTriggerStatusTransition, ItemID: 9, NewValues: map[string]any{"status_id": 5, "action_id": 99}},
			wantMatch: false,
		},
		{
			name:           "targeted event for this action",
			event:          &models.ActionEvent{EventType: models.ActionTriggerStatusTransition, ItemID: 9, NewValues: map[string]any{"status_id": 5, "action_id": 7}},
			wantMatch:      true,
			wantPosition:   0,
			wantTriggerTyp: models.ActionTriggerStatusTransition,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := service.matchesTrigger(action, tt.event); got != tt.wantMatch {
				t.Fatalf("matchesTrigger = %v, want %v", got, tt.wantMatch)
			}
			matched := service.matchTrigger(action, tt.event)
			if tt.wantMatch {
				if matched == nil {
					t.Fatalf("matchTrigger = nil, want position %d", tt.wantPosition)
				}
				if matched.Position != tt.wantPosition {
					t.Fatalf("matchTrigger position = %d, want %d", matched.Position, tt.wantPosition)
				}
				if matched.TriggerType != tt.wantTriggerTyp {
					t.Fatalf("matchTrigger type = %q, want %q", matched.TriggerType, tt.wantTriggerTyp)
				}
			} else if matched != nil {
				t.Fatalf("matchTrigger = %+v, want nil", matched)
			}
		})
	}
}

// A pre-migration action loaded without trigger rows still matches through its
// legacy trigger_type/trigger_config columns.
func TestLegacyTriggerFallsBackToColumns(t *testing.T) {
	service := &ActionService{}
	action := &models.Action{
		ID:            3,
		TriggerType:   models.ActionTriggerStatusTransition,
		TriggerConfig: `{"to_status_id": 4}`,
	}
	event := &models.ActionEvent{EventType: models.ActionTriggerStatusTransition, ItemID: 1, NewValues: map[string]any{"status_id": 4}}
	if !service.matchesTrigger(action, event) {
		t.Fatal("legacy single trigger did not match")
	}
	matched := service.matchTrigger(action, event)
	if matched == nil || matched.Position != 0 || matched.TriggerType != models.ActionTriggerStatusTransition {
		t.Fatalf("legacy match = %+v, want position 0 status_transition", matched)
	}
}

// respond_to_cascades is evaluated per trigger: a cascade is admitted only
// when the matching trigger opts in.
func TestCascadeAdmissionIsPerTrigger(t *testing.T) {
	service := &ActionService{}
	action := &models.Action{
		ID: 11,
		Triggers: []models.ActionTrigger{
			{Position: 0, TriggerType: models.ActionTriggerItemCreated},
			{Position: 1, TriggerType: models.ActionTriggerItemUpdated, TriggerConfig: `{"respond_to_cascades": true}`},
		},
	}
	cascade := &models.ActionEvent{EventType: models.ActionTriggerItemCreated, ItemID: 1, TriggeredByAction: true, NewValues: map[string]any{}}
	if service.matchesTrigger(action, cascade) {
		t.Fatal("item_created trigger without respond_to_cascades must not match a cascade")
	}

	allowed := &models.ActionEvent{EventType: models.ActionTriggerItemUpdated, ItemID: 1, TriggeredByAction: true, NewValues: map[string]any{}}
	if !service.matchesTrigger(action, allowed) {
		t.Fatal("item_updated trigger with respond_to_cascades must match a cascade")
	}
}

// A single event starts a multi-trigger action at most once even when several
// of its triggers share the type and filters.
func TestOverlappingTriggersStartOnce(t *testing.T) {
	service := &ActionService{}
	action := &models.Action{
		ID: 21,
		Triggers: []models.ActionTrigger{
			{Position: 0, TriggerType: models.ActionTriggerSCMPRHeadUpdated},
			{Position: 1, TriggerType: models.ActionTriggerSCMPRHeadUpdated},
		},
	}
	event := &models.ActionEvent{EventType: models.ActionTriggerSCMPRHeadUpdated, ItemID: 1, NewValues: map[string]any{}}
	matches := 0
	for _, trigger := range action.EffectiveTriggers() {
		if service.triggerConfigMatches(trigger, event) {
			matches++
		}
	}
	if matches != 2 {
		t.Fatalf("config matches = %d, want both overlapping triggers to evaluate", matches)
	}
	// The dispatcher starts one execution per action, so the action-level
	// matcher reports a single boolean match.
	if !service.matchesTrigger(action, event) {
		t.Fatal("overlapping triggers must still match the action")
	}
}

// An empty trigger type must survive normalization so validation rejects it;
// silently dropping it would promote a secondary trigger and delete the
// primary on an otherwise-valid legacy PATCH.
func TestNormalizeActionTriggersKeepsEmptyTypeForValidation(t *testing.T) {
	normalized := normalizeActionTriggers([]models.ActionTrigger{
		{TriggerType: ""},
		{TriggerType: models.ActionTriggerItemCreated},
	})
	if len(normalized) != 2 {
		t.Fatalf("normalized len = %d, want 2 so validation rejects the empty primary", len(normalized))
	}
	if normalized[0].TriggerType != "" || normalized[0].Position != 0 {
		t.Fatalf("normalized[0] = %+v, want the empty primary preserved at position 0", normalized[0])
	}
	if normalized[1].TriggerType != models.ActionTriggerItemCreated || normalized[1].Position != 1 {
		t.Fatalf("normalized[1] = %+v, want the secondary at position 1", normalized[1])
	}
}
