//go:build test

package agentskills

import (
	"strings"
	"testing"

	"windshift/internal/models"
)

func TestTestCaseStandardFitsSavedPageActivationBudget(t *testing.T) {
	body, usage, err := RenderActivation(TestCaseStandardBody, []models.SkillPageReference{{ID: 1, SnapshotTitle: "Team Test Case Standard", ContentSnapshot: TestCaseStandardPage}})
	if err != nil {
		t.Fatal(err)
	}
	if usage.Bytes > MaxBodyBytes || usage.EstimatedTokens > MaxActivationTokens || !strings.Contains(body, "TC-05") || !strings.Contains(body, "## Review pass") || !strings.Contains(body, "Never store secrets") {
		t.Fatalf("activation contract: %+v / %s", usage, body)
	}
}
