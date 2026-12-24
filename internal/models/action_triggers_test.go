//go:build test

package models

import "testing"

func TestEffectiveTriggersFallsBackToLegacyColumns(t *testing.T) {
	action := &Action{ID: 5, TriggerType: ActionTriggerItemCreated, TriggerConfig: `{"item_type_id": 2}`}
	triggers := action.EffectiveTriggers()
	if len(triggers) != 1 {
		t.Fatalf("EffectiveTriggers len = %d, want 1", len(triggers))
	}
	if triggers[0].TriggerType != ActionTriggerItemCreated || triggers[0].TriggerConfig != `{"item_type_id": 2}` || triggers[0].Position != 0 {
		t.Fatalf("EffectiveTriggers = %+v, want legacy trigger at position 0", triggers[0])
	}

	empty := (&Action{}).EffectiveTriggers()
	if len(empty) != 0 {
		t.Fatalf("EffectiveTriggers for triggerless action = %+v, want empty", empty)
	}
}

func TestEffectiveTriggersPrefersOrderedList(t *testing.T) {
	action := &Action{
		TriggerType: ActionTriggerManual,
		Triggers: []ActionTrigger{
			{Position: 0, TriggerType: ActionTriggerStatusTransition},
			{Position: 1, TriggerType: ActionTriggerSCMPRLinked},
		},
	}
	triggers := action.EffectiveTriggers()
	if len(triggers) != 2 || triggers[1].TriggerType != ActionTriggerSCMPRLinked {
		t.Fatalf("EffectiveTriggers = %+v, want the ordered list", triggers)
	}
}

func TestSetPrimaryTriggerMirrorsFirstTrigger(t *testing.T) {
	action := &Action{
		Triggers: []ActionTrigger{
			{Position: 0, TriggerType: ActionTriggerCommentCreated, TriggerConfig: `{"from_customer": true}`},
			{Position: 1, TriggerType: ActionTriggerSCMPRMerged},
		},
	}
	action.SetPrimaryTrigger()
	if action.TriggerType != ActionTriggerCommentCreated || action.TriggerConfig != `{"from_customer": true}` {
		t.Fatalf("primary trigger = %q/%q, want comment_created", action.TriggerType, action.TriggerConfig)
	}
}

func TestHasManualTriggerDetectsAnyPosition(t *testing.T) {
	action := &Action{
		TriggerType: ActionTriggerStatusTransition,
		Triggers: []ActionTrigger{
			{Position: 0, TriggerType: ActionTriggerStatusTransition},
			{Position: 1, TriggerType: ActionTriggerManual},
		},
	}
	if !action.HasManualTrigger() {
		t.Fatal("HasManualTrigger = false, want true for a non-primary manual trigger")
	}
	if (&Action{TriggerType: ActionTriggerItemCreated}).HasManualTrigger() {
		t.Fatal("HasManualTrigger = true for an automatic-only action")
	}
}

func TestReconcilePrimaryTriggerFoldsLegacyPatch(t *testing.T) {
	action := &Action{
		TriggerType:   ActionTriggerItemUpdated,
		TriggerConfig: `{"field_name": "title"}`,
		Triggers: []ActionTrigger{
			{Position: 0, TriggerType: ActionTriggerStatusTransition, TriggerConfig: `{}`},
			{Position: 1, TriggerType: ActionTriggerCommentCreated},
		},
	}
	action.ReconcilePrimaryTrigger()
	if action.Triggers[0].TriggerType != ActionTriggerItemUpdated || action.Triggers[0].TriggerConfig != `{"field_name": "title"}` {
		t.Fatalf("reconciled primary = %+v, want legacy patch folded in", action.Triggers[0])
	}
	if action.Triggers[1].TriggerType != ActionTriggerCommentCreated {
		t.Fatal("reconcile must not touch non-primary triggers")
	}
}
