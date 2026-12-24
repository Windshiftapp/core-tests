//go:build test

package services

import (
	"testing"

	"windshift/internal/models"
)

// The durable SCM event key must include the PR head revision so two head
// updates for the same item/PR are distinct journal entries rather than
// collapsing onto one key.
func TestStableSCMEventKeyDistinguishesPRHeads(t *testing.T) {
	event := func(headSHA, previousHeadSHA string, seq int) *models.ActionEvent {
		return &models.ActionEvent{
			EventType:   models.ActionTriggerSCMPRHeadUpdated,
			WorkspaceID: 1,
			ItemID:      2,
			NewValues: map[string]any{
				"repo.workspace_repository_id": 3,
				"pr.number":                    7,
				"pr.head_sha":                  headSHA,
				"pr.base_sha":                  "base",
				"pr.previous_head_sha":         previousHeadSHA,
				"pr.observation_seq":           seq,
			},
		}
	}

	first := stableSCMEventKey(event("sha-a", "sha-0", 1))
	second := stableSCMEventKey(event("sha-b", "sha-a", 2))
	if first == second {
		t.Fatalf("distinct heads produced the same durable key %q", first)
	}
	if first != stableSCMEventKey(event("sha-a", "sha-0", 1)) {
		t.Fatal("the same transition must produce the same durable key")
	}
	// Force-pushing back to a previously observed head is a distinct
	// transition (A→B vs C→B) even though the resulting head is the same.
	if stableSCMEventKey(event("sha-b", "sha-a", 2)) == stableSCMEventKey(event("sha-b", "sha-c", 4)) {
		t.Fatal("A→B and C→B collided on the durable key")
	}
	// A→B→A→B repeats the same transition; the monotonic observation sequence
	// keeps each observation distinct.
	if stableSCMEventKey(event("sha-b", "sha-a", 2)) == stableSCMEventKey(event("sha-b", "sha-a", 4)) {
		t.Fatal("repeated A→B transitions collided on the durable key")
	}

	// A linked and a head-updated event for the same PR remain distinct by type.
	linked := event("sha-a", "sha-0", 1)
	linked.EventType = models.ActionTriggerSCMPRLinked
	if stableSCMEventKey(linked) == first {
		t.Fatal("scm_pr_linked and scm_pr_head_updated collided")
	}
}
