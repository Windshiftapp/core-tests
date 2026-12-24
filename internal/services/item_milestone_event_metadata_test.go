//go:build test

package services

import (
	"encoding/json"
	"testing"

	"windshift/internal/itemevents"
)

// TestAddMilestoneWithContextStoresAutomationMetadata guards the SCM milestone
// attachment path: the committed fact, not just the post-commit emitter, must
// carry the originating chain, cascade depth, and source application. Checking
// only an emitter would miss a regression where AddMilestoneWithContext passed
// the context to the emitter but dropped it from the transactional update.
func TestAddMilestoneWithContextStoresAutomationMetadata(t *testing.T) {
	db := createNotificationEmissionTestDB(t)
	env := setupNotificationEmissionTestEnv(t, db)

	milestoneID := actionItemInsertID(t, db, `
		INSERT INTO milestones (name, description, status, is_global, workspace_id)
		VALUES ('Release', '', 'planning', true, NULL)
	`)

	svc := NewItemUpdateApplicationService(db, nil)
	result, changed, err := svc.AddMilestoneWithContext(env.userID, "", env.itemID, milestoneID, ActionContext{
		TriggeredByAction: true,
		ExecutionChainID:  "chain-42",
		CascadeDepth:      3,
		SourceApplication: "scm",
	})
	if err != nil {
		t.Fatalf("AddMilestoneWithContext: %v", err)
	}
	if !changed {
		t.Fatal("AddMilestoneWithContext reported no change for a new attachment")
	}
	if result == nil || result.Item == nil || len(result.Item.Milestones) == 0 {
		t.Fatalf("attached item did not reload its milestones: %+v", result)
	}

	var sourceKind, sourceRef, correlationID, payload string
	if err := db.QueryRow(`
		SELECT source_kind, COALESCE(source_ref, ''), COALESCE(correlation_id, ''), payload
		FROM domain_events
		WHERE aggregate_type = 'item' AND aggregate_id = ? AND event_type = ?
		ORDER BY id DESC
		LIMIT 1
	`, env.itemID, itemevents.Updated).Scan(&sourceKind, &sourceRef, &correlationID, &payload); err != nil {
		t.Fatalf("read committed item fact: %v", err)
	}
	if sourceKind != "automation" || sourceRef != "scm" || correlationID != "chain-42" {
		t.Fatalf("committed fact provenance = kind %q ref %q correlation %q, want automation/scm/chain-42",
			sourceKind, sourceRef, correlationID)
	}

	var decoded itemevents.UpdatedV1
	if err := json.Unmarshal([]byte(payload), &decoded); err != nil {
		t.Fatalf("decode committed fact payload: %v", err)
	}
	if decoded.Automation == nil {
		t.Fatal("committed fact payload has no automation context")
	}
	if decoded.Automation.ExecutionChainID != "chain-42" ||
		decoded.Automation.CascadeDepth != 3 ||
		decoded.Automation.SourceApplication != "scm" ||
		!decoded.Automation.TriggeredByAction {
		t.Fatalf("committed fact automation = %+v", *decoded.Automation)
	}
}
