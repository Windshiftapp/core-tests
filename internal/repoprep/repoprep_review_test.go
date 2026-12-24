package repoprep_test

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"windshift/internal/repoprep"
)

// TestPrepare_ReviewChecksOutExactRevision proves a review checkout stays on
// the immutable head revision even after the PR branch moved, and creates no
// pushable agent-runs branch.
func TestPrepare_ReviewChecksOutExactRevision(t *testing.T) {
	origin, base := seedOrigin(t)
	prHead := seedBranchOnOrigin(t, origin, "feature/review", "review.txt")

	// Move the PR branch past the revision the action observed.
	if err := os.WriteFile(filepath.Join(origin, "later.txt"), []byte("later\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	run(t, origin, "git", "checkout", "-q", "feature/review")
	run(t, origin, "git", "add", "-A")
	run(t, origin, "git", "commit", "-q", "-m", "branch moved")
	moved := strings.TrimSpace(out(t, origin, "git", "rev-parse", "feature/review"))
	run(t, origin, "git", "checkout", "-q", "main")
	if moved == prHead {
		t.Fatal("seed bug: branch did not advance")
	}

	p := newPreparer(t)
	pr, err := p.Prepare(context.Background(), repoprep.RepoSpec{
		WorkspaceID:     7,
		RepoSlug:        "acme/widget",
		RemoteURL:       origin,
		BaseRef:         "main",
		ReviewHeadSHA:   prHead,
		ReviewBaseSHA:   base,
		ReviewFetchRefs: []string{"feature/review", "refs/pull/7/head"},
	}, 77)
	if err != nil {
		t.Fatalf("Prepare: %v", err)
	}
	if pr.Branch != "agent-review/run-77" {
		t.Errorf("branch=%q want agent-review/run-77", pr.Branch)
	}
	if pr.BaseCommit != prHead {
		t.Errorf("base commit=%q want reviewed head %q", pr.BaseCommit, prHead)
	}
	if got := strings.TrimSpace(out(t, pr.Path, "git", "rev-parse", "HEAD")); got != prHead {
		t.Errorf("checkout HEAD=%q want reviewed head %q (branch moved to %q)", got, prHead, moved)
	}
	if _, err := os.Stat(filepath.Join(pr.Path, "review.txt")); err != nil {
		t.Errorf("reviewed revision file missing: %v", err)
	}
	if _, err := os.Stat(filepath.Join(pr.Path, "later.txt")); !os.IsNotExist(err) {
		t.Errorf("checkout contains work from a later head; err=%v", err)
	}
	// Both revisions must be present so the agent can diff them exactly.
	if got := strings.TrimSpace(out(t, pr.Path, "git", "rev-parse", base+"^{commit}")); got != base {
		t.Errorf("review base %q not available in checkout: %q", base, got)
	}
	if got := strings.TrimSpace(out(t, pr.Path, "git", "diff", "--name-only", base+"..."+prHead)); !strings.Contains(got, "review.txt") || strings.Contains(got, "later.txt") {
		t.Errorf("review diff should cover only the reviewed revision, got %q", got)
	}
}

// TestPrepare_ReviewRejectsMissingRevision rejects a review checkout without
// both immutable revisions instead of silently reviewing the branch tip.
func TestPrepare_ReviewRejectsMissingRevision(t *testing.T) {
	origin, _ := seedOrigin(t)
	p := newPreparer(t)
	_, err := p.Prepare(context.Background(), repoprep.RepoSpec{
		WorkspaceID:     7,
		RepoSlug:        "acme/widget",
		RemoteURL:       origin,
		BaseRef:         "main",
		ReviewHeadSHA:   "not-a-sha",
		ReviewBaseSHA:   "also-not-a-sha",
		ReviewFetchRefs: []string{"main"},
	}, 78)
	if err == nil || !strings.Contains(err.Error(), "review") {
		t.Fatalf("Prepare error = %v, want review revision rejection", err)
	}
}
