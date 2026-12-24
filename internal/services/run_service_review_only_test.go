//go:build test

package services

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"windshift/internal/models"
	"windshift/internal/repoprep"
	"windshift/internal/repository"
)

// TestRunService_ReviewRunWithCommitDoesNotPush drives a local review run that
// commits in its checkout. The branch must not reach the remote, and the hook
// must see an empty branch so no PR can be opened.
func TestRunService_ReviewRunWithCommitDoesNotPush(t *testing.T) {
	ctx := context.Background()
	db := newRunServiceTestDB(t)
	repoDB := repository.NewAgentRunRepository(db)
	origin := seedOriginRepo(t, "main")
	base := gitIn(t, origin, "rev-parse", "main")
	gitIn(t, origin, "checkout", "-q", "-b", "feature/review")
	if err := os.WriteFile(filepath.Join(origin, "REVIEW.txt"), []byte("review me\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	gitIn(t, origin, "add", "-A")
	gitIn(t, origin, "commit", "-q", "-m", "review change")
	head := gitIn(t, origin, "rev-parse", "feature/review")
	gitIn(t, origin, "checkout", "-q", "main")

	runner := RunnerFunc(func(_ context.Context, input RunInput, _ EventSink) RunnerResult {
		gitIn(t, input.WorkspacePath, "config", "user.email", "agent@windshift.local")
		gitIn(t, input.WorkspacePath, "config", "user.name", "windshift-agent")
		if err := os.WriteFile(filepath.Join(input.WorkspacePath, "AGENT.txt"), []byte("agent commit\n"), 0o644); err != nil {
			t.Error(err)
		}
		gitIn(t, input.WorkspacePath, "add", "-A")
		gitIn(t, input.WorkspacePath, "commit", "-q", "-m", "must not be pushed")
		return RunnerResult{Status: models.AgentRunStatusSucceeded}
	})

	hookCh := make(chan PostRunInfo, 1)
	svc, err := NewRunService(repoDB, RunServiceOptions{
		Runner:   runner,
		Preparer: newTestPreparer(t),
		Logger:   silentLogger(t),
		PostRunHook: PostRunHookFunc(func(_ context.Context, info PostRunInfo) {
			hookCh <- info
		}),
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Start(ctx, RunRequest{
		WorkspaceID: 1,
		Repo: &repoprep.RepoSpec{
			WorkspaceID:     1,
			RepoSlug:        "acme/widget",
			RemoteURL:       origin,
			BaseRef:         "main",
			ReviewHeadSHA:   head,
			ReviewBaseSHA:   base,
			ReviewFetchRefs: []string{"feature/review"},
		},
		Trigger: &models.RunTrigger{Kind: "review", Review: &models.ReviewRunSpec{
			ActionID: 1, ItemID: 2, WorkspaceRepositoryID: 3, RepoSlug: "acme/widget", PRNumber: 4,
			BaseSHA: base, HeadSHA: head,
		}},
	}); err != nil {
		t.Fatalf("start: %v", err)
	}
	svc.Wait()
	var info PostRunInfo
	select {
	case info = <-hookCh:
	default:
		t.Fatal("post-run hook was not invoked for the review run")
	}
	if info.Status != models.AgentRunStatusSucceeded {
		t.Fatalf("status = %q, want succeeded", info.Status)
	}
	if info.Trigger == nil || !info.Trigger.IsReview() {
		t.Fatalf("review hook lost its trigger: %+v", info.Trigger)
	}
	if info.Branch != "" || info.BaseCommit != "" {
		t.Fatalf("review hook must not report a delivered branch, got %q %q", info.Branch, info.BaseCommit)
	}
	for _, ref := range []string{"refs/heads/agent-review/run-1", "refs/heads/agent-runs/run-1"} {
		if _, err := exec.Command("git", "-C", origin, "rev-parse", "--verify", ref).Output(); err == nil {
			t.Fatalf("review run pushed %s to the remote", ref)
		}
	}
	if got := strings.TrimSpace(gitIn(t, origin, "rev-parse", "feature/review")); got != head {
		t.Fatalf("review changed the PR branch: got %s want %s", got, head)
	}
}
