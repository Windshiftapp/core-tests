//go:build test

package services

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"windshift/internal/auth"
	"windshift/internal/models"
	"windshift/internal/repository"
)

func seedReviewBindingRepo(t *testing.T, st *bindingTestStack) (bindingID, repoID int) {
	t.Helper()
	if _, err := st.DB.Exec(`INSERT INTO scm_providers(slug, name, provider_type, auth_method, base_url)
		VALUES ('review-gh', 'Review GitHub', 'github', 'pat', 'https://github.example.com')`); err != nil {
		t.Fatalf("seed scm provider: %v", err)
	}
	if _, err := st.DB.Exec(`INSERT INTO workspace_scm_connections(workspace_id, scm_provider_id) VALUES (1, (SELECT id FROM scm_providers WHERE slug='review-gh'))`); err != nil {
		t.Fatalf("seed scm connection: %v", err)
	}
	var connID int
	if err := st.DB.QueryRow(`SELECT id FROM workspace_scm_connections WHERE workspace_id=1`).Scan(&connID); err != nil {
		t.Fatal(err)
	}
	if _, err := st.DB.Exec(`INSERT INTO workspace_repositories(workspace_scm_connection_id, repository_external_id, repository_name, repository_url)
		VALUES (?, '77', 'acme/widget', 'https://github.example.com/acme/widget')`, connID); err != nil {
		t.Fatalf("seed workspace repository: %v", err)
	}
	if err := st.DB.QueryRow(`SELECT id FROM workspace_repositories WHERE repository_name='acme/widget'`).Scan(&repoID); err != nil {
		t.Fatal(err)
	}
	bindingID, err := st.Bindings.Insert(context.Background(), &models.WorkspaceAgentBinding{
		WorkspaceID: 1, ActingUserID: st.AgentID, ActingUserKind: ActingIdentityKindAgent,
		ProfileType: models.AgentProfileCoding, Lifecycle: models.AgentLifecycleReady,
		RepoSlug: "acme/widget", RepoBaseRef: "main", SCMConnectionID: &connID,
		TargetPoolID: ptrInt(4), CreatedByUserID: ptrInt(st.AdminID),
	})
	if err != nil {
		t.Fatalf("seed binding: %v", err)
	}
	return bindingID, repoID
}

func reviewRequest(st *bindingTestStack, bindingID, repoID, itemID, head int) ReviewDispatchRequest {
	return ReviewDispatchRequest{
		WorkspaceID: 1, ActionID: 11, ExecutionLogID: 22, ItemID: itemID, BindingID: bindingID, ActorUserID: st.AdminID,
		WorkspaceRepositoryID: repoID, RepoSlug: "acme/widget", PRNumber: 7, PRTitle: "Review me",
		PRURL: "https://github.example.com/acme/widget/pull/7", BaseBranch: "main", HeadBranch: "feature/review",
		BaseSHA: strings.Repeat(fmt.Sprintf("%x", head+1), 40), HeadSHA: strings.Repeat(fmt.Sprintf("%x", head+2), 40),
	}
}

func TestBindingService_DispatchReviewQueuesOneReviewRunPerRevision(t *testing.T) {
	ctx := context.Background()
	st := newBindingTestStack(t, true)
	st.BS.scmCreds = &fakeSCMCreds{token: "tok", providerType: "github", baseURL: "https://github.example.com"}
	bindingID, repoID := seedReviewBindingRepo(t, st)
	itemID := seedItem(t, st.DB, 1)
	req := reviewRequest(st, bindingID, repoID, itemID, 0)

	first, err := st.BS.DispatchReview(ctx, req)
	if err != nil {
		t.Fatalf("DispatchReview: %v", err)
	}
	if first.Duplicate || first.RunID == 0 || first.ReviewID == 0 {
		t.Fatalf("first dispatch = %+v", first)
	}
	run, err := repository.NewAgentRunRepository(st.DB).Get(ctx, first.RunID)
	if err != nil {
		t.Fatal(err)
	}
	if !run.Trigger.IsReview() || run.Trigger.Review.HeadSHA != req.HeadSHA || run.Trigger.Review.ActionID != 11 {
		t.Fatalf("persisted trigger = %+v", run.Trigger)
	}
	if run.TriggeredByUserID == nil || *run.TriggeredByUserID != st.AdminID {
		t.Fatalf("triggered_by = %v, want configuring user %d", run.TriggeredByUserID, st.AdminID)
	}

	dup, err := st.BS.DispatchReview(ctx, req)
	if err != nil {
		t.Fatalf("duplicate DispatchReview: %v", err)
	}
	if !dup.Duplicate || dup.RunID != 0 {
		t.Fatalf("duplicate dispatch = %+v", dup)
	}
	var runCount int
	if err := st.DB.QueryRow(`SELECT COUNT(*) FROM agent_runs`).Scan(&runCount); err != nil {
		t.Fatal(err)
	}
	if runCount != 1 {
		t.Fatalf("duplicate queued a second run (runs=%d)", runCount)
	}

	// A newer head is a distinct review key.
	next := req
	next.HeadSHA = strings.Repeat("e", 40)
	second, err := st.BS.DispatchReview(ctx, next)
	if err != nil {
		t.Fatalf("new revision DispatchReview: %v", err)
	}
	if second.Duplicate || second.RunID == 0 {
		t.Fatalf("new revision dispatch = %+v", second)
	}
	if err := st.DB.QueryRow(`SELECT COUNT(*) FROM agent_runs`).Scan(&runCount); err != nil {
		t.Fatal(err)
	}
	if runCount != 2 {
		t.Fatalf("agent runs = %d, want 2", runCount)
	}
}

func TestBindingService_DispatchReviewFailsWhenAgentOrRepoUnavailable(t *testing.T) {
	ctx := context.Background()
	st := newBindingTestStack(t, true)
	st.BS.scmCreds = &fakeSCMCreds{token: "tok", providerType: "github", baseURL: "https://github.example.com"}
	bindingID, repoID := seedReviewBindingRepo(t, st)
	itemID := seedItem(t, st.DB, 1)

	wrongRepo := reviewRequest(st, bindingID, repoID, itemID, 1)
	wrongRepo.RepoSlug = "acme/other"
	if _, err := st.BS.DispatchReview(ctx, wrongRepo); !errors.Is(err, ErrReviewRepoAccess) {
		t.Fatalf("unbound repo error = %v, want ErrReviewRepoAccess", err)
	}

	unknownRepo := reviewRequest(st, bindingID, 999999, itemID, 2)
	if _, err := st.BS.DispatchReview(ctx, unknownRepo); !errors.Is(err, ErrReviewRepoAccess) {
		t.Fatalf("unknown repository id error = %v, want ErrReviewRepoAccess", err)
	}

	// The same slug on another SCM connection is a different repository the
	// binding was not authorized for.
	if _, err := st.DB.Exec(`INSERT INTO scm_providers(slug, name, provider_type, auth_method, base_url)
		VALUES ('review-gh-2', 'Other GitHub', 'github', 'pat', 'https://other.example.com')`); err != nil {
		t.Fatal(err)
	}
	if _, err := st.DB.Exec(`INSERT INTO workspace_scm_connections(workspace_id, scm_provider_id)
		VALUES (1, (SELECT id FROM scm_providers WHERE slug='review-gh-2'))`); err != nil {
		t.Fatal(err)
	}
	if _, err := st.DB.Exec(`INSERT INTO workspace_repositories(workspace_scm_connection_id, repository_external_id, repository_name, repository_url)
		VALUES ((SELECT id FROM workspace_scm_connections WHERE scm_provider_id=(SELECT id FROM scm_providers WHERE slug='review-gh-2')), '78', 'acme/widget', 'https://other.example.com/acme/widget')`); err != nil {
		t.Fatal(err)
	}
	var otherRepoID int
	if err := st.DB.QueryRow(`SELECT id FROM workspace_repositories WHERE repository_external_id='78'`).Scan(&otherRepoID); err != nil {
		t.Fatal(err)
	}
	otherConnection := reviewRequest(st, bindingID, otherRepoID, itemID, 4)
	if _, err := st.BS.DispatchReview(ctx, otherConnection); !errors.Is(err, ErrReviewRepoAccess) {
		t.Fatalf("other-connection repository error = %v, want ErrReviewRepoAccess", err)
	}

	if _, err := st.DB.Exec(`UPDATE workspace_agent_bindings SET lifecycle='paused' WHERE id=?`, bindingID); err != nil {
		t.Fatal(err)
	}
	if _, err := st.BS.DispatchReview(ctx, reviewRequest(st, bindingID, repoID, itemID, 3)); !errors.Is(err, ErrReviewBindingUnavailable) {
		t.Fatalf("paused binding error = %v, want ErrReviewBindingUnavailable", err)
	}
	var runCount int
	if err := st.DB.QueryRow(`SELECT COUNT(*) FROM agent_runs`).Scan(&runCount); err != nil {
		t.Fatal(err)
	}
	if runCount != 0 {
		t.Fatalf("failed dispatches queued %d runs, want 0", runCount)
	}
}

func TestBindingService_HasReadyCodingAgent(t *testing.T) {
	ctx := context.Background()
	st := newBindingTestStack(t, false)
	ready, err := st.Bindings.Insert(ctx, &models.WorkspaceAgentBinding{
		WorkspaceID: 1, ActingUserID: st.AgentID, ActingUserKind: ActingIdentityKindAgent,
		ProfileType: models.AgentProfileCoding, Lifecycle: models.AgentLifecycleReady, CreatedByUserID: ptrInt(st.AdminID),
	})
	if err != nil {
		t.Fatal(err)
	}
	paused, err := st.Bindings.Insert(ctx, &models.WorkspaceAgentBinding{
		WorkspaceID: 1, ActingUserID: st.SvcUserID, ActingUserKind: ActingIdentityKindAgent,
		ProfileType: models.AgentProfileCoding, Lifecycle: models.AgentLifecyclePaused, CreatedByUserID: ptrInt(st.AdminID),
	})
	if err != nil {
		t.Fatal(err)
	}
	if !st.BS.HasReadyCodingAgent(1, ready) {
		t.Error("ready coding binding rejected")
	}
	if st.BS.HasReadyCodingAgent(1, paused) {
		t.Error("paused binding accepted")
	}
	if st.BS.HasReadyCodingAgent(2, ready) {
		t.Error("binding accepted in another workspace")
	}
}

func TestBindingService_ReviewPromptCarriesExactRevisionAndLinkedPRContext(t *testing.T) {
	ctx := context.Background()
	st := newBindingTestStack(t, false)
	bindingID, repoID := seedReviewBindingRepo(t, st)
	itemID := seedItem(t, st.DB, 1)
	binding, err := st.Bindings.Get(ctx, bindingID)
	if err != nil {
		t.Fatal(err)
	}
	head := strings.Repeat("a", 40)
	base := strings.Repeat("b", 40)
	for _, row := range []struct {
		repoID int
		pr     string
		title  string
		head   string
	}{
		{repoID, "7", "Tighten review flow", head},
		{repoID, "8", "Sibling PR", strings.Repeat("c", 40)},
	} {
		if _, err := st.DB.Exec(`INSERT INTO item_scm_links(item_id, workspace_repository_id, link_type, external_id, title, state, head_sha, base_sha)
			VALUES (?, ?, 'pull_request', ?, ?, 'open', ?, ?)`, itemID, row.repoID, row.pr, row.title, row.head, base); err != nil {
			t.Fatal(err)
		}
	}
	spec := &models.ReviewRunSpec{
		ActionID: 11, ItemID: itemID, WorkspaceRepositoryID: repoID, RepoSlug: "acme/widget",
		PRNumber: 7, PRTitle: "Tighten review flow", PRURL: "https://github.example.com/acme/widget/pull/7",
		BaseBranch: "main", HeadBranch: "feature/review", BaseSHA: base, HeadSHA: head,
	}
	prompt := st.BS.reviewRunPrompt(ctx, binding, spec)
	for _, want := range []string{
		"Review-only run", "acme/widget#7", head, base,
		"git diff " + base + "..." + head,
		"Other pull requests linked to this work item", "acme/widget#8", "Sibling PR",
		"Prioritize concrete defects", // embedded code_reviewer instructions
		"No findings.", "Coverage incomplete", "Do not commit",
	} {
		if !strings.Contains(prompt, want) {
			t.Errorf("review prompt missing %q:\n%s", want, prompt)
		}
	}
	if strings.Contains(prompt, "acme/widget#7 Tighten review flow") && strings.Contains(prompt, "- `acme/widget#7`") {
		t.Errorf("target PR duplicated in the other-PR list:\n%s", prompt)
	}
}

func TestReviewRunScopesNeverWidenExplicitBindingScopes(t *testing.T) {
	narrow := []string{"items:read", "users:read", "items:write", "pages:write"}
	got, ok := reviewRunScopes(narrow)
	if !ok || strings.Join(got, ",") != "items:read,users:read" {
		t.Fatalf("narrow scopes = %v ok=%t, want items:read,users:read", got, ok)
	}
	if _, ok := reviewRunScopes([]string{"items:write", "pages:write"}); ok {
		t.Fatal("write-only binding scopes must fail closed")
	}
	def, ok := reviewRunScopes(nil)
	if !ok {
		t.Fatal("unscoped binding should use the read-only preset")
	}
	for _, scope := range def {
		switch scope {
		case "items:write", "pages:write", "actions:write", "links:write":
			t.Fatalf("default review scopes contain write scope %q: %v", scope, def)
		}
	}
	if strings.Join(def, ",") != strings.Join(auth.DefaultCodingAgentPrivateTestScopes, ",") {
		t.Fatalf("default review scopes = %v, want private-test preset %v", def, auth.DefaultCodingAgentPrivateTestScopes)
	}
}

func TestBindingService_RerunRejectsReviewRuns(t *testing.T) {
	ctx := context.Background()
	st := newBindingTestStack(t, true)
	itemID := seedItem(t, st.DB, 1)
	bindingID, err := st.Bindings.Insert(ctx, &models.WorkspaceAgentBinding{
		WorkspaceID: 1, ActingUserID: st.AgentID, ActingUserKind: ActingIdentityKindAgent,
		ProfileType: models.AgentProfileCoding, Lifecycle: models.AgentLifecycleReady, CreatedByUserID: ptrInt(st.AdminID),
	})
	if err != nil {
		t.Fatal(err)
	}
	head := strings.Repeat("a", 40)
	base := strings.Repeat("b", 40)
	if _, err := repository.NewAgentRunRepository(st.DB).Insert(ctx, &models.AgentRun{
		WorkspaceID: 1, ItemID: &itemID, BindingID: &bindingID, Status: models.AgentRunStatusSucceeded,
		Trigger: &models.RunTrigger{Kind: "review", Review: &models.ReviewRunSpec{
			ActionID: 3, ItemID: itemID, WorkspaceRepositoryID: 4, RepoSlug: "acme/widget",
			PRNumber: 7, BaseSHA: base, HeadSHA: head,
		}},
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := st.BS.RerunForItem(ctx, itemID, st.AdminID); !errors.Is(err, ErrRerunReviewUnsupported) {
		t.Fatalf("rerun error = %v, want ErrRerunReviewUnsupported", err)
	}
}

func TestBindingService_ResolveRunInputsRequiresReviewTargetRepo(t *testing.T) {
	ctx := context.Background()
	st := newBindingTestStack(t, true)
	bindingID, repoID := seedReviewBindingRepo(t, st)
	itemID := seedItem(t, st.DB, 1)
	base := strings.Repeat("a", 40)
	head := strings.Repeat("b", 40)
	// Seed a second provider with the same slug. A queued review must not
	// resolve against that connection after the binding changes.
	if _, err := st.DB.Exec(`INSERT INTO scm_providers(slug, name, provider_type, auth_method, base_url)
		VALUES ('review-gh-3', 'Other GitHub', 'github', 'pat', 'https://other.example.com')`); err != nil {
		t.Fatal(err)
	}
	if _, err := st.DB.Exec(`INSERT INTO workspace_scm_connections(workspace_id, scm_provider_id)
		VALUES (1, (SELECT id FROM scm_providers WHERE slug='review-gh-3'))`); err != nil {
		t.Fatal(err)
	}
	if _, err := st.DB.Exec(`INSERT INTO workspace_repositories(workspace_scm_connection_id, repository_external_id, repository_name, repository_url)
		VALUES ((SELECT id FROM workspace_scm_connections WHERE scm_provider_id=(SELECT id FROM scm_providers WHERE slug='review-gh-3')), '79', 'acme/widget', 'https://other.example.com/acme/widget')`); err != nil {
		t.Fatal(err)
	}
	var otherRepoID int
	if err := st.DB.QueryRow(`SELECT id FROM workspace_repositories WHERE repository_external_id='79'`).Scan(&otherRepoID); err != nil {
		t.Fatal(err)
	}

	run := &models.AgentRun{
		ID: 1, WorkspaceID: 1, ItemID: &itemID, BindingID: &bindingID, Status: models.AgentRunStatusQueued,
		Trigger: &models.RunTrigger{Kind: "review", Review: &models.ReviewRunSpec{
			ActionID: 4, ItemID: itemID, WorkspaceRepositoryID: otherRepoID, RepoSlug: "ACME/WIDGET",
			PRNumber: 7, BaseSHA: base, HeadSHA: head,
		}},
	}
	if _, err := st.BS.ResolveRunInputs(ctx, run); !errors.Is(err, ErrReviewRepoAccess) {
		t.Fatalf("other-connection target repo error = %v, want ErrReviewRepoAccess", err)
	}

	run.Trigger.Review.WorkspaceRepositoryID = repoID
	inputs, err := st.BS.ResolveRunInputs(ctx, run)
	if err != nil {
		t.Fatalf("case-insensitive target resolve: %v", err)
	}
	if len(inputs.Repos) != 1 || inputs.Repos[0].ReviewHeadSHA != head || inputs.Repos[0].ReviewBaseSHA != base || !inputs.Repos[0].ReadOnly {
		t.Fatalf("review repo inputs = %+v, want exact read-only checkout", inputs.Repos)
	}
	for _, ref := range inputs.Repos[0].ReviewFetchRefs {
		if ref == "" {
			t.Fatal("empty review fetch ref")
		}
	}
}
