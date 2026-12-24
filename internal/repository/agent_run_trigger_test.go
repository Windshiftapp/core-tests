//go:build test

package repository

import (
	"reflect"
	"testing"

	"windshift/internal/models"
	"windshift/internal/testutils"
)

func TestAgentRunTriggerRoundTrip(t *testing.T) {
	t.Parallel()
	tdb := testutils.CreateTestDB(t, true)
	defer tdb.Close()
	seed := tdb.SeedTestData(t)
	runs := NewAgentRunRepository(tdb.GetDatabase())
	for _, tc := range []struct {
		name    string
		trigger models.RunTrigger
	}{
		{"empty", models.RunTrigger{}},
		{"continuation", models.RunTrigger{ContinuePRNumber: 37, ContinueRepoSlug: "org/repo", ContinueHeadBranch: "work", ContinueCommentID: 21, ContinueEventID: 17}},
		{"event only", models.RunTrigger{ContinueEventID: 54}},
		{"review only", models.RunTrigger{Review: &models.ReviewRunSpec{PRNumber: 31, RepoSlug: "org/review"}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			id, err := runs.Insert(t.Context(), &models.AgentRun{WorkspaceID: seed.WorkspaceID, Trigger: &tc.trigger})
			if err != nil {
				t.Fatal(err)
			}
			got, err := runs.Get(t.Context(), id)
			if err != nil {
				t.Fatal(err)
			}
			if tc.name == "empty" {
				var isNull bool
				if err := tdb.QueryRow("SELECT trigger_json IS NULL FROM agent_runs WHERE id = ?", id).Scan(&isNull); err != nil || !isNull || got.Trigger != nil {
					t.Fatalf("expected SQL NULL and nil trigger, got %v, %+v, %v", isNull, got.Trigger, err)
				}
			} else if !reflect.DeepEqual(got.Trigger, &tc.trigger) {
				t.Fatalf("trigger = %+v, want %+v", got.Trigger, tc.trigger)
			}
		})
	}
}
