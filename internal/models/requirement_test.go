//go:build test

package models

import "testing"

func TestFormatRequirementKeyUsesLiveWorkspacePrefix(t *testing.T) {
	keys := RequirementKeySettings{WorkspaceKey: "CRM", Segment: "SPEC"}
	if got := keys.Format(42); got != "CRM-SPEC-42" {
		t.Fatalf("got %q", got)
	}
	keys.WorkspaceKey = "SALES"
	if got := keys.Format(42); got != "SALES-SPEC-42" {
		t.Fatalf("rename should follow live workspace key, got %q", got)
	}
}
