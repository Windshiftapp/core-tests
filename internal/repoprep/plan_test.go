//go:build test

package repoprep_test

import (
	"testing"

	"windshift/internal/repoprep"
)

// TestPlanWorkspace pins the shared layout: one repo lands at the workspace
// root (no subdir), several land under one named subdir each, with collisions
// disambiguated.
func TestPlanWorkspace(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		slugs    []string
		wantMult bool
		wantSub  []string
	}{
		{
			name:     "single repo sits at the root",
			slugs:    []string{"acme/core"},
			wantMult: false,
			wantSub:  []string{"core"},
		},
		{
			name:     "several repos get one subdir each",
			slugs:    []string{"acme/core", "acme/core-tests", "acme/core"},
			wantMult: true,
			wantSub:  []string{"core", "core-tests", "core-2"},
		},
		{
			name:     "a generated suffix cannot collide with a real name",
			slugs:    []string{"a/core", "b/core", "c/core-2"},
			wantMult: true,
			wantSub:  []string{"core", "core-2", "core-2-2"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			layout := repoprep.PlanWorkspace(tt.slugs)
			if layout.Multi != tt.wantMult {
				t.Errorf("Multi = %v, want %v", layout.Multi, tt.wantMult)
			}
			if len(layout.Subdirs) != len(tt.wantSub) {
				t.Fatalf("Subdirs = %v, want %v", layout.Subdirs, tt.wantSub)
			}
			for i := range tt.wantSub {
				if layout.Subdirs[i] != tt.wantSub[i] {
					t.Errorf("Subdirs[%d] = %q, want %q", i, layout.Subdirs[i], tt.wantSub[i])
				}
			}
		})
	}
}

// TestCheckoutBranch pins the shared branch and push decision so the host and
// sandbox runners cannot disagree on what a checkout carries or pushes.
func TestCheckoutBranch(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		runID    int
		review   bool
		cont     string
		want     string
		wantPush bool
	}{
		{name: "fresh run branch", runID: 42, want: "agent-runs/run-42", wantPush: true},
		{name: "continuation reuses the PR head", runID: 42, cont: "feature/x", want: "feature/x", wantPush: true},
		{name: "review never pushes", runID: 42, review: true, want: "agent-review/run-42", wantPush: false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			branch, push := repoprep.CheckoutBranch(tt.runID, tt.review, tt.cont)
			if branch != tt.want {
				t.Errorf("branch = %q, want %q", branch, tt.want)
			}
			if push != tt.wantPush {
				t.Errorf("push = %v, want %v", push, tt.wantPush)
			}
		})
	}
}
