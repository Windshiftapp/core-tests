//go:build test

package services

import (
	"strings"
	"testing"
)

func e2bCheckoutEnv() map[string]string {
	return map[string]string{"WS_URL": "https://ws.example", "WS_TOKEN": "tok", "WS_WORKSPACE_KEY": "ws"}
}

func TestPlanE2BCheckoutRejectsInvalidRepositorySegments(t *testing.T) {
	t.Parallel()
	for _, slug := range []string{"./repo", "owner/..", "owner/%2F", "owner/name?query"} {
		plan, err := planE2BCheckout("https://ws.example/api", 42, JobSpec{
			Repos: []JobRepo{{WorkspaceID: 1, Slug: slug}},
		}, e2bCheckoutEnv())
		if err == nil || !strings.Contains(err.Error(), "bad repo slug") || plan.Script != "" {
			t.Errorf("slug %q: expected rejection without a script, got error %v, script length %d", slug, err, len(plan.Script))
		}
	}
}

// TestPlanE2BCheckoutSingleRepoClonesIntoEmptyRoot is the regression for the
// single-repo layout: the managed ws.toml must be written after the clone, not
// before it, or git refuses to clone into a non-empty workspace root.
func TestPlanE2BCheckoutSingleRepoClonesIntoEmptyRoot(t *testing.T) {
	t.Parallel()

	plan, err := planE2BCheckout("https://ws.example/api", 42, JobSpec{
		Repos: []JobRepo{{WorkspaceID: 1, Slug: "owner/repo", BaseRef: "main"}},
	}, e2bCheckoutEnv())
	if err != nil {
		t.Fatalf("planE2BCheckout: %v", err)
	}

	clone := strings.Index(plan.Script, "git clone")
	if !strings.Contains(plan.Script, "'https://ws.example/api/git-proxy/1/owner/repo'") {
		t.Fatal("checkout does not use the workspace-scoped repository URL")
	}
	write := strings.Index(plan.Script, "write_config ")
	if clone < 0 {
		t.Fatalf("script has no clone:\n%s", plan.Script)
	}
	if write < 0 || write < clone {
		t.Fatalf("managed ws.toml must be written after the clone; clone=%d write=%d\n%s", clone, write, plan.Script)
	}
	if strings.Contains(plan.Script, `cat > "/tmp/windshift-workspace/ws.toml"`) {
		t.Fatalf("script writes ws.toml directly into the clone destination before cloning:\n%s", plan.Script)
	}
	if got := strings.Count(plan.Script, "write_config "); got != 1 {
		t.Fatalf("single repo write_config calls = %d, want 1:\n%s", got, plan.Script)
	}
	if len(plan.Repos) != 1 {
		t.Fatalf("plan.Repos = %+v", plan.Repos)
	}
	if plan.Repos[0].Path != "/tmp/windshift-workspace" {
		t.Errorf("single repo path = %q, want the workspace root", plan.Repos[0].Path)
	}
	if plan.Repos[0].Branch != "agent-runs/run-42" || !plan.Repos[0].Push {
		t.Errorf("single repo branch/push = %q/%v, want agent-runs/run-42/true", plan.Repos[0].Branch, plan.Repos[0].Push)
	}
}

// TestPlanE2BCheckoutConfigReplacesRepoFile pins the injection guard: the
// managed config is written by an atomic replace (mv -f) after checkout, so a
// ws.toml the repository ships cannot survive or redirect the agent.
func TestPlanE2BCheckoutConfigReplacesRepoFile(t *testing.T) {
	t.Parallel()

	plan, err := planE2BCheckout("https://ws.example/api", 42, JobSpec{
		Repos: []JobRepo{{WorkspaceID: 1, Slug: "owner/repo", BaseRef: "main"}},
	}, e2bCheckoutEnv())
	if err != nil {
		t.Fatalf("planE2BCheckout: %v", err)
	}
	if !strings.Contains(plan.Script, `mv -f "$tmp" "$dir/ws.toml"`) {
		t.Fatalf("managed config must replace the destination atomically:\n%s", plan.Script)
	}
	if !strings.Contains(plan.Script, `rm -f "$tmp"`) {
		t.Fatalf("managed config must clear the temp path first:\n%s", plan.Script)
	}
	if !strings.Contains(plan.Script, "url = \"https://ws.example\"") {
		t.Fatalf("managed config not embedded in the script:\n%s", plan.Script)
	}
}

// TestPlanE2BCheckoutMultiRepoWritesRootAfterClones pins the multi-repo layout:
// one subdir per repo plus a workspace-root config, all after the checkouts.
func TestPlanE2BCheckoutMultiRepoWritesRootAfterClones(t *testing.T) {
	t.Parallel()

	plan, err := planE2BCheckout("https://ws.example/api", 7, JobSpec{
		Repos: []JobRepo{
			{WorkspaceID: 1, Slug: "owner/core", BaseRef: "main"},
			{WorkspaceID: 1, Slug: "owner/core-tests", BaseRef: "main"},
		},
	}, e2bCheckoutEnv())
	if err != nil {
		t.Fatalf("planE2BCheckout: %v", err)
	}
	if got := strings.Count(plan.Script, "write_config "); got != 3 {
		t.Fatalf("multi repo write_config calls = %d, want 3 (two checkouts + root):\n%s", got, plan.Script)
	}
	lastClone := strings.LastIndex(plan.Script, "git clone")
	rootWrite := strings.LastIndex(plan.Script, `write_config '/tmp/windshift-workspace'`)
	if rootWrite < 0 || rootWrite < lastClone {
		t.Fatalf("workspace-root config must be written after every clone; root=%d lastClone=%d", rootWrite, lastClone)
	}
	if len(plan.Repos) != 2 {
		t.Fatalf("plan.Repos = %+v", plan.Repos)
	}
	if plan.Repos[0].Path != "/tmp/windshift-workspace/core" || plan.Repos[1].Path != "/tmp/windshift-workspace/core-tests" {
		t.Errorf("multi repo paths = %q, %q", plan.Repos[0].Path, plan.Repos[1].Path)
	}
}

func TestPlanE2BCheckoutBranchSelection(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		repo       JobRepo
		wantBranch string
		wantPush   bool
	}{
		{
			name:       "fresh run",
			repo:       JobRepo{WorkspaceID: 1, Slug: "owner/repo", BaseRef: "main"},
			wantBranch: "agent-runs/run-42",
			wantPush:   true,
		},
		{
			name:       "continuation reuses the PR head",
			repo:       JobRepo{WorkspaceID: 1, Slug: "owner/repo", ContinueBranch: "feature/x"},
			wantBranch: "feature/x",
			wantPush:   true,
		},
		{
			name:       "review never pushes",
			repo:       JobRepo{WorkspaceID: 1, Slug: "owner/repo", ReadOnly: true, ReviewHeadSHA: "deadbeef"},
			wantBranch: "agent-review/run-42",
			wantPush:   false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			plan, err := planE2BCheckout("https://ws.example/api", 42, JobSpec{Repos: []JobRepo{tt.repo}}, e2bCheckoutEnv())
			if err != nil {
				t.Fatalf("planE2BCheckout: %v", err)
			}
			if len(plan.Repos) != 1 {
				t.Fatalf("plan.Repos = %+v", plan.Repos)
			}
			if plan.Repos[0].Branch != tt.wantBranch {
				t.Errorf("branch = %q, want %q", plan.Repos[0].Branch, tt.wantBranch)
			}
			if plan.Repos[0].Push != tt.wantPush {
				t.Errorf("push = %v, want %v", plan.Repos[0].Push, tt.wantPush)
			}
		})
	}
}

// TestPlanE2BCheckoutQuotesRefsAsShellLiterals pins the injection guard: a
// valid git ref may contain $, `, ; and quotes, so refs must be single-quoted
// shell words and reach git verbatim rather than being expanded.
func TestPlanE2BCheckoutQuotesRefsAsShellLiterals(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		ref  string
		want string
	}{
		{
			name: "command substitution stays literal",
			ref:  `main$(touch /tmp/pwned);echo`,
			want: `'main$(touch /tmp/pwned);echo'`,
		},
		{
			name: "embedded single quote is escaped",
			ref:  `feature/o'brien`,
			want: `'feature/o'\''brien'`,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			plan, err := planE2BCheckout("https://ws.example/api", 42, JobSpec{
				Repos: []JobRepo{{WorkspaceID: 1, Slug: "owner/repo", BaseRef: tt.ref}},
			}, e2bCheckoutEnv())
			if err != nil {
				t.Fatalf("planE2BCheckout: %v", err)
			}
			if !strings.Contains(plan.Script, "--branch "+tt.want) {
				t.Fatalf("ref not single-quoted as %s:\n%s", tt.want, plan.Script)
			}
			if strings.Contains(plan.Script, `--branch "`+tt.ref+`"`) {
				t.Fatalf("ref double-quoted (shell would expand it):\n%s", plan.Script)
			}
		})
	}
}
