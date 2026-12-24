//go:build test

package services

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"windshift/internal/auth"
	"windshift/internal/models"
)

// fakeScriptTokens is an ActionScriptTokenManager that records every mint and
// revoke so tests can assert the credential lifecycle without a database.
type fakeScriptTokens struct {
	mu          sync.Mutex
	mintedFor   []int
	revokedIDs  []int
	permissions [][]string
	isTemporary []bool
	token       string
	mintErr     error
	revokeErr   error
}

func (f *fakeScriptTokens) CreateToken(userID int, request models.APITokenCreate) (*models.APITokenResponse, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.mintErr != nil {
		return nil, f.mintErr
	}
	f.mintedFor = append(f.mintedFor, userID)
	f.permissions = append(f.permissions, append([]string(nil), request.Permissions...))
	f.isTemporary = append(f.isTemporary, request.IsTemporary)
	token := f.token
	if token == "" {
		token = "crw_fake"
	}
	return &models.APITokenResponse{
		Token:    token,
		APIToken: models.APIToken{ID: 77, UserID: userID},
	}, nil
}

func (f *fakeScriptTokens) RevokeToken(tokenID, userID int) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.revokedIDs = append(f.revokedIDs, tokenID)
	return f.revokeErr
}

// fakeScriptDispatcher records requests and returns a canned response.
type fakeScriptDispatcher struct {
	mu       sync.Mutex
	calls    []ScriptAPIRequest
	bearers  []string
	response ScriptAPIResponse
	err      error
}

func (f *fakeScriptDispatcher) Dispatch(_ context.Context, bearer string, req ScriptAPIRequest) (ScriptAPIResponse, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, req)
	f.bearers = append(f.bearers, bearer)
	if f.err != nil {
		return ScriptAPIResponse{}, f.err
	}
	return f.response, nil
}

// fakeScriptMarker records write-ahead reconciliation markers and rejects a
// second marker for the same log, mirroring the repository's invalid-state
// denial for an already-promoted execution.
type fakeScriptMarker struct {
	mu    sync.Mutex
	calls []int
	err   error
}

func (f *fakeScriptMarker) MarkScriptWritePending(executionLogID int) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.err != nil {
		return f.err
	}
	for _, id := range f.calls {
		if id == executionLogID {
			return fmt.Errorf("execution log %d is not in a markable state", executionLogID)
		}
	}
	f.calls = append(f.calls, executionLogID)
	return nil
}

func scriptConfig(t *testing.T, cfg models.ExecuteScriptNodeConfig) string {
	t.Helper()
	encoded, err := json.Marshal(cfg)
	if err != nil {
		t.Fatalf("marshal config: %v", err)
	}
	return string(encoded)
}

func newScriptExecutionContext(actorUserID int) *models.ExecutionContext {
	return &models.ExecutionContext{
		EffectiveActorID: actorUserID,
		Event: &models.ActionEvent{
			EventType:   models.ActionTriggerItemCreated,
			ItemID:      11,
			WorkspaceID: 3,
			ActorUserID: 99,
		},
		Variables: map[string]any{},
	}
}

func TestExecuteScriptExecutor_MintsExecutorScopedCredentialAndStoresOutput(t *testing.T) {
	tokens := &fakeScriptTokens{token: "crw_executor"}
	dispatcher := &fakeScriptDispatcher{response: ScriptAPIResponse{Status: 201, Body: []byte(`{"id":42}`)}}
	executor := NewExecuteScriptExecutor(tokens, dispatcher)

	node := &models.ActionNode{
		ID:       9,
		NodeType: models.ActionNodeExecuteScript,
		NodeConfig: scriptConfig(t, models.ExecuteScriptNodeConfig{
			Source: `const res = windshift.api.request({ method: 'POST', path: '/items/11/comments', body: { content: 'hi' } });
return { id: res.body.id, status: res.status, ok: res.ok };`,
			OutputVariable: "script_out",
		}),
	}
	ctx := newScriptExecutionContext(55)
	step := &models.StepResult{}

	if err := executor.Execute(node, ctx, step); err != nil {
		t.Fatalf("Execute returned error: %v", err)
	}

	// The output variable is populated for downstream nodes and the step trace.
	output, ok := ctx.Variables["script_out"].(map[string]any)
	if !ok {
		t.Fatalf("script_out missing or wrong type: %#v", ctx.Variables["script_out"])
	}
	if output["id"] != float64(42) || output["status"] != float64(201) || output["ok"] != true {
		t.Fatalf("unexpected script output: %#v", output)
	}
	if step.Output["script_out"] == nil || step.Output["result"] == nil {
		t.Fatalf("step output missing result: %#v", step.Output)
	}
	if step.Output["api_calls"] != 1 {
		t.Fatalf("expected 1 api call, got %#v", step.Output["api_calls"])
	}

	// The token is minted for the effective executor, never the triggering user.
	if len(tokens.mintedFor) != 1 || tokens.mintedFor[0] != 55 {
		t.Fatalf("expected token minted for executor 55, got %v", tokens.mintedFor)
	}
	if len(tokens.isTemporary) != 1 || !tokens.isTemporary[0] {
		t.Fatalf("expected a temporary token, got %v", tokens.isTemporary)
	}
	if len(tokens.permissions) != 1 || !containsScope(tokens.permissions[0], auth.ScopeItemsWrite) {
		t.Fatalf("expected action scopes on token, got %v", tokens.permissions)
	}
	// The credential is revoked after the run.
	if len(tokens.revokedIDs) != 1 || tokens.revokedIDs[0] != 77 {
		t.Fatalf("expected token 77 revoked, got %v", tokens.revokedIDs)
	}

	// The dispatch carries the minted bearer, not a script-supplied value.
	if len(dispatcher.bearers) != 1 || dispatcher.bearers[0] != "crw_executor" {
		t.Fatalf("expected minted bearer on dispatch, got %v", dispatcher.bearers)
	}
	if len(dispatcher.calls) != 1 || dispatcher.calls[0].Path != "/items/11/comments" || dispatcher.calls[0].Method != "POST" {
		t.Fatalf("unexpected dispatch request: %#v", dispatcher.calls)
	}
}

func containsScope(scopes []string, want string) bool {
	for _, scope := range scopes {
		if scope == want {
			return true
		}
	}
	return false
}

func TestExecuteScriptExecutor_NoEffectiveActorFailsClosed(t *testing.T) {
	tokens := &fakeScriptTokens{}
	dispatcher := &fakeScriptDispatcher{}
	executor := NewExecuteScriptExecutor(tokens, dispatcher)

	node := &models.ActionNode{
		NodeType:   models.ActionNodeExecuteScript,
		NodeConfig: scriptConfig(t, models.ExecuteScriptNodeConfig{Source: "return 1;"}),
	}
	ctx := newScriptExecutionContext(0)
	step := &models.StepResult{}

	err := executor.Execute(node, ctx, step)
	if err == nil || !strings.Contains(err.Error(), "no effective executor identity") {
		t.Fatalf("expected identity error, got %v", err)
	}
	if len(tokens.mintedFor) != 0 {
		t.Fatalf("must not mint a token without an executor, got %v", tokens.mintedFor)
	}
}

func TestExecuteScriptExecutor_InactiveExecutorFailsClosed(t *testing.T) {
	tokens := &fakeScriptTokens{mintErr: errors.New("cannot create token for inactive user")}
	dispatcher := &fakeScriptDispatcher{}
	executor := NewExecuteScriptExecutor(tokens, dispatcher)

	node := &models.ActionNode{
		NodeType:   models.ActionNodeExecuteScript,
		NodeConfig: scriptConfig(t, models.ExecuteScriptNodeConfig{Source: "windshift.api.request({ method: 'GET', path: '/items/1' }); return 1;"}),
	}
	ctx := newScriptExecutionContext(55)
	step := &models.StepResult{}

	err := executor.Execute(node, ctx, step)
	if err == nil || !strings.Contains(err.Error(), "inactive user") {
		t.Fatalf("expected inactive-user failure, got %v", err)
	}
	if len(dispatcher.calls) != 0 {
		t.Fatalf("must not dispatch without a credential, got %v", dispatcher.calls)
	}
}

func TestExecuteScriptExecutor_PolicyViolationIsFatalAndUncatchable(t *testing.T) {
	tokens := &fakeScriptTokens{}
	dispatcher := &fakeScriptDispatcher{}
	executor := NewExecuteScriptExecutor(tokens, dispatcher)

	// A try/catch must not be able to swallow a policy violation.
	node := &models.ActionNode{
		NodeType: models.ActionNodeExecuteScript,
		NodeConfig: scriptConfig(t, models.ExecuteScriptNodeConfig{
			Source: `try { windshift.api.request({ method: 'GET', path: '/admin/users' }); } catch (e) { return 'caught'; }
return 'ran';`,
		}),
	}
	ctx := newScriptExecutionContext(55)
	step := &models.StepResult{}

	err := executor.Execute(node, ctx, step)
	if err == nil {
		t.Fatal("expected policy violation to fail the node")
	}
	var policy *ErrScriptAPIPolicy
	if !errors.As(err, &policy) {
		t.Fatalf("expected ErrScriptAPIPolicy, got %T: %v", err, err)
	}
	if len(dispatcher.calls) != 0 {
		t.Fatalf("must not dispatch a disallowed route, got %v", dispatcher.calls)
	}
	if _, ok := ctx.Variables["script_result"]; ok {
		t.Fatal("fatal policy violation must not record a result")
	}
}

func TestExecuteScriptExecutor_APICallBudgetIsEnforced(t *testing.T) {
	tokens := &fakeScriptTokens{}
	dispatcher := &fakeScriptDispatcher{}
	executor := NewExecuteScriptExecutor(tokens, dispatcher)

	node := &models.ActionNode{
		NodeType: models.ActionNodeExecuteScript,
		NodeConfig: scriptConfig(t, models.ExecuteScriptNodeConfig{
			Source:      "for (let i = 0; i < 3; i++) { windshift.api.request({ method: 'GET', path: '/items/1' }); } return 1;",
			MaxAPICalls: 2,
		}),
	}
	ctx := newScriptExecutionContext(55)
	step := &models.StepResult{}

	err := executor.Execute(node, ctx, step)
	if err == nil || !strings.Contains(err.Error(), "budget of 2 exceeded") {
		t.Fatalf("expected budget error, got %v", err)
	}
	if len(dispatcher.calls) != 2 {
		t.Fatalf("expected exactly 2 dispatched calls, got %d", len(dispatcher.calls))
	}
}

func TestExecuteScriptExecutor_TimeoutInterruptsRunawayScript(t *testing.T) {
	tokens := &fakeScriptTokens{}
	dispatcher := &fakeScriptDispatcher{}
	executor := NewExecuteScriptExecutor(tokens, dispatcher)

	node := &models.ActionNode{
		NodeType: models.ActionNodeExecuteScript,
		NodeConfig: scriptConfig(t, models.ExecuteScriptNodeConfig{
			Source:    "while (true) {}",
			TimeoutMs: 50,
		}),
	}
	ctx := newScriptExecutionContext(55)
	step := &models.StepResult{}

	start := time.Now()
	err := executor.Execute(node, ctx, step)
	if err == nil || !strings.Contains(err.Error(), "timed out") {
		t.Fatalf("expected timeout error, got %v", err)
	}
	if elapsed := time.Since(start); elapsed > 5*time.Second {
		t.Fatalf("timeout did not interrupt promptly: %s", elapsed)
	}
}

func TestExecuteScriptExecutor_RejectsUnsupportedResults(t *testing.T) {
	cases := []struct {
		name   string
		source string
	}{
		{name: "function", source: "return function () {};"},
		{name: "promise", source: "return Promise.resolve(1);"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			executor := NewExecuteScriptExecutor(&fakeScriptTokens{}, &fakeScriptDispatcher{})
			node := &models.ActionNode{
				NodeType:   models.ActionNodeExecuteScript,
				NodeConfig: scriptConfig(t, models.ExecuteScriptNodeConfig{Source: tc.source}),
			}
			ctx := newScriptExecutionContext(55)
			if err := executor.Execute(node, ctx, &models.StepResult{}); err == nil {
				t.Fatalf("expected unsupported result to fail, got nil")
			}
		})
	}
}

func TestExecuteScriptExecutor_RejectsReservedOutputVariable(t *testing.T) {
	executor := NewExecuteScriptExecutor(&fakeScriptTokens{}, &fakeScriptDispatcher{})
	node := &models.ActionNode{
		NodeType:   models.ActionNodeExecuteScript,
		NodeConfig: scriptConfig(t, models.ExecuteScriptNodeConfig{Source: "return 1;", OutputVariable: "actor_user_id"}),
	}
	err := executor.Execute(node, newScriptExecutionContext(55), &models.StepResult{})
	if err == nil || !strings.Contains(err.Error(), "reserved") {
		t.Fatalf("expected reserved-variable error, got %v", err)
	}
}

func TestExecuteScriptExecutor_BoundsConsoleOutput(t *testing.T) {
	executor := NewExecuteScriptExecutor(&fakeScriptTokens{}, &fakeScriptDispatcher{})
	node := &models.ActionNode{
		NodeType: models.ActionNodeExecuteScript,
		NodeConfig: scriptConfig(t, models.ExecuteScriptNodeConfig{
			Source: "for (let i = 0; i < 500; i++) { console.log('line ' + i + ' ' + 'x'.repeat(64)); } return 1;",
		}),
	}
	ctx := newScriptExecutionContext(55)
	step := &models.StepResult{}
	if err := executor.Execute(node, ctx, step); err != nil {
		t.Fatalf("Execute returned error: %v", err)
	}
	lines, _ := step.Output["console"].([]string)
	if len(lines) == 0 || len(lines) > maxScriptConsoleEntries {
		t.Fatalf("console entries not bounded: %d", len(lines))
	}
	if step.Output["console_truncated"] != true {
		t.Fatalf("expected console truncation flag, got %#v", step.Output["console_truncated"])
	}
}

func TestValidateScriptAPIRequest(t *testing.T) {
	cases := []struct {
		name    string
		method  string
		path    string
		wantErr bool
	}{
		{name: "allowed read", method: "GET", path: "/items/1"},
		{name: "allowed write", method: "POST", path: "/items/1/comments"},
		{name: "allowed query", method: "GET", path: "/items?workspace_id=3"},
		{name: "relative only", method: "GET", path: "items/1", wantErr: true},
		{name: "absolute url", method: "GET", path: "https://evil.example/items/1", wantErr: true},
		{name: "protocol relative", method: "GET", path: "//evil.example/items/1", wantErr: true},
		{name: "traversal", method: "GET", path: "/items/../../admin/users", wantErr: true},
		{name: "disallowed resource", method: "GET", path: "/admin/users", wantErr: true},
		{name: "delegation resource", method: "POST", path: "/actions", wantErr: true},
		{name: "token minting", method: "POST", path: "/agent-runs", wantErr: true},
		{name: "delete method", method: "DELETE", path: "/items/1", wantErr: true},
		{name: "backslash", method: "GET", path: "/items\\1", wantErr: true},
		{name: "fragment", method: "GET", path: "/items/1#frag", wantErr: true},
		{name: "rest prefix", method: "GET", path: "/rest/api/v2/items/1", wantErr: true},
		{name: "bulk update resets cascade", method: "POST", path: "/items/bulk-update", wantErr: true},
		{name: "bulk patch resets cascade", method: "POST", path: "/items/bulk-patch", wantErr: true},
		{name: "bulk delete", method: "POST", path: "/items/bulk-delete", wantErr: true},
		{name: "bulk transition preserves provenance", method: "POST", path: "/items/bulk-transition"},
		{name: "create item", method: "POST", path: "/items"},
		{name: "update item", method: "PATCH", path: "/items/7"},
		{name: "transition item", method: "POST", path: "/items/7/transition"},
		{name: "comment on item", method: "POST", path: "/items/7/comments"},
		{name: "change type drops provenance", method: "POST", path: "/items/7/change-type", wantErr: true},
		{name: "merge drops provenance", method: "POST", path: "/items/7/merge", wantErr: true},
		{name: "create link drops provenance", method: "POST", path: "/links", wantErr: true},
		{name: "unlisted resource mutation", method: "POST", path: "/milestones", wantErr: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			normalized, err := ValidateScriptAPIRequest(tc.method, tc.path)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("expected error for %s %s, got normalized %q", tc.method, tc.path, normalized)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if !strings.HasPrefix(normalized, "/") {
				t.Fatalf("expected normalized path, got %q", normalized)
			}
		})
	}
}

func TestInProcessV2Dispatcher_SendsMintedBearerToV2Path(t *testing.T) {
	var gotAuth, gotPath, gotMethod string
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		gotPath = r.URL.Path
		gotMethod = r.Method
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`{"id":1}`))
	})
	dispatcher := NewInProcessV2Dispatcher(handler, 0)

	resp, err := dispatcher.Dispatch(context.Background(), "crw_minted", ScriptAPIRequest{Method: "post", Path: "/items/5/comments", Body: []byte(`{}`)})
	if err != nil {
		t.Fatalf("Dispatch error: %v", err)
	}
	if resp.Status != http.StatusCreated || string(resp.Body) != `{"id":1}` {
		t.Fatalf("unexpected response: %#v", resp)
	}
	if gotAuth != "Bearer crw_minted" {
		t.Fatalf("expected minted bearer, got %q", gotAuth)
	}
	if gotPath != "/rest/api/v2/items/5/comments" || gotMethod != "POST" {
		t.Fatalf("unexpected target: %s %s", gotMethod, gotPath)
	}
}

func TestInProcessV2Dispatcher_TruncatesOversizedResponse(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(strings.Repeat("x", 2048)))
	})
	dispatcher := NewInProcessV2Dispatcher(handler, 100)

	resp, err := dispatcher.Dispatch(context.Background(), "crw_minted", ScriptAPIRequest{Method: "GET", Path: "/items/1"})
	if err != nil {
		t.Fatalf("Dispatch error: %v", err)
	}
	if !resp.Truncated || len(resp.Body) != 100 {
		t.Fatalf("expected 100-byte truncated body, got len=%d truncated=%v", len(resp.Body), resp.Truncated)
	}
}

func TestInProcessV2Dispatcher_RejectsDisallowedRoute(t *testing.T) {
	called := false
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		called = true
	})
	dispatcher := NewInProcessV2Dispatcher(handler, 0)

	_, err := dispatcher.Dispatch(context.Background(), "crw_minted", ScriptAPIRequest{Method: "GET", Path: "/admin/users"})
	var policy *ErrScriptAPIPolicy
	if !errors.As(err, &policy) {
		t.Fatalf("expected policy error, got %v", err)
	}
	if called {
		t.Fatal("handler must not run for a disallowed route")
	}
}

func TestActionScriptScopesExcludeDelegationAndDestructiveScopes(t *testing.T) {
	forbidden := []string{
		auth.ScopeAdminUsersRead, auth.ScopeAdminUsersWrite,
		auth.ScopeActionsRead, auth.ScopeActionsWrite,
		auth.ScopeMCPAccess,
		auth.ScopeItemsDelete, auth.ScopePagesDelete, auth.ScopeMilestonesDelete,
		auth.ScopeAssetsRead, auth.ScopeTestsRead,
	}
	for _, scope := range forbidden {
		if containsScope(ActionScriptScopes, scope) {
			t.Errorf("action script scopes must not include %q", scope)
		}
	}
	if err := auth.ValidateScopes(ActionScriptScopes); err != nil {
		t.Fatalf("action script scopes are not all valid: %v", err)
	}
}

func TestActionScriptProvenanceCarriesCascadeContext(t *testing.T) {
	ctx := &models.ExecutionContext{
		Action:           &models.Action{ID: 4},
		ChainID:          "chain-1",
		EffectiveActorID: 55,
		Event:            &models.ActionEvent{CascadeDepth: 2},
	}
	prov := provenanceFromExecution(ctx, 9)
	if prov.ActionID != 4 || prov.NodeID != 9 || prov.ExecutionChainID != "chain-1" {
		t.Fatalf("unexpected provenance: %#v", prov)
	}
	// Script calls are one step below the trigger that started the action.
	if prov.CascadeDepth != 3 {
		t.Fatalf("expected cascade depth 3, got %d", prov.CascadeDepth)
	}
	ac := prov.ActionContext()
	if !ac.TriggeredByAction || ac.CascadeDepth != 3 || ac.ExecutionChainID != "chain-1" {
		t.Fatalf("unexpected action context: %#v", ac)
	}

	stamped := WithActionScriptProvenance(context.Background(), prov)
	got, ok := ActionScriptProvenanceFrom(stamped)
	if !ok || got.NodeID != 9 {
		t.Fatalf("provenance did not round-trip: %#v ok=%v", got, ok)
	}
	if _, ok := ActionScriptProvenanceFrom(context.Background()); ok {
		t.Fatal("plain context must not carry provenance")
	}
}

func TestExecuteScriptExecutor_ReturnedGetterStaysInsideCredentialWindow(t *testing.T) {
	tokens := &fakeScriptTokens{token: "crw_getter"}
	dispatcher := &fakeScriptDispatcher{response: ScriptAPIResponse{Status: 200, Body: []byte(`{"id":1}`)}}
	executor := NewExecuteScriptExecutor(tokens, dispatcher)

	// A returned getter is still script code: sobek evaluates it during export,
	// so it must run under the watchdog and before the credential is revoked.
	node := &models.ActionNode{
		NodeType: models.ActionNodeExecuteScript,
		NodeConfig: scriptConfig(t, models.ExecuteScriptNodeConfig{
			Source: `return { get value() { windshift.api.request({ method: 'GET', path: '/items/1' }); return 7; } };`,
		}),
	}
	ctx := newScriptExecutionContext(55)
	step := &models.StepResult{}

	if err := executor.Execute(node, ctx, step); err != nil {
		t.Fatalf("Execute returned error: %v", err)
	}
	if len(tokens.mintedFor) != 1 || len(tokens.revokedIDs) != 1 {
		t.Fatalf("getter credential leaked: minted=%v revoked=%v", tokens.mintedFor, tokens.revokedIDs)
	}
	if len(dispatcher.calls) != 1 {
		t.Fatalf("expected the getter's call to dispatch once, got %d", len(dispatcher.calls))
	}
	output, ok := ctx.Variables["script_result"].(map[string]any)
	if !ok || output["value"] != float64(7) {
		t.Fatalf("unexpected getter output: %#v", ctx.Variables["script_result"])
	}
}

func TestExecuteScriptExecutor_ThrowingGetterRevokesCredential(t *testing.T) {
	tokens := &fakeScriptTokens{token: "crw_getter"}
	dispatcher := &fakeScriptDispatcher{response: ScriptAPIResponse{Status: 200, Body: []byte(`{}`)}}
	executor := NewExecuteScriptExecutor(tokens, dispatcher)

	node := &models.ActionNode{
		NodeType: models.ActionNodeExecuteScript,
		NodeConfig: scriptConfig(t, models.ExecuteScriptNodeConfig{
			Source: `return { get value() { windshift.api.request({ method: 'GET', path: '/items/1' }); throw new Error('boom'); } };`,
		}),
	}
	ctx := newScriptExecutionContext(55)

	if err := executor.Execute(node, ctx, &models.StepResult{}); err == nil {
		t.Fatal("expected a throwing getter to fail the node")
	}
	if len(tokens.mintedFor) != 1 || len(tokens.revokedIDs) != 1 {
		t.Fatalf("throwing getter credential leaked: minted=%v revoked=%v", tokens.mintedFor, tokens.revokedIDs)
	}
}

func TestExecuteScriptExecutor_LoopingGetterTimesOut(t *testing.T) {
	tokens := &fakeScriptTokens{}
	dispatcher := &fakeScriptDispatcher{}
	executor := NewExecuteScriptExecutor(tokens, dispatcher)

	node := &models.ActionNode{
		NodeType: models.ActionNodeExecuteScript,
		NodeConfig: scriptConfig(t, models.ExecuteScriptNodeConfig{
			Source:    `return { get value() { while (true) {} } };`,
			TimeoutMs: 50,
		}),
	}
	ctx := newScriptExecutionContext(55)

	start := time.Now()
	err := executor.Execute(node, ctx, &models.StepResult{})
	if err == nil || !strings.Contains(err.Error(), "timed out") {
		t.Fatalf("expected a looping getter to time out, got %v", err)
	}
	if elapsed := time.Since(start); elapsed > 5*time.Second {
		t.Fatalf("looping getter was not interrupted promptly: %s", elapsed)
	}
}

func TestExecuteScriptExecutor_ReconciliationFlagTracksMutatingWrites(t *testing.T) {
	cases := []struct {
		name           string
		method         string
		path           string
		wantReconciled bool
	}{
		{name: "comment write", method: "POST", path: "/items/1/comments", wantReconciled: true},
		{name: "patch write", method: "PATCH", path: "/items/1", wantReconciled: true},
		{name: "read only", method: "GET", path: "/items/1", wantReconciled: false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			tokens := &fakeScriptTokens{token: "crw_write"}
			dispatcher := &fakeScriptDispatcher{response: ScriptAPIResponse{Status: 200, Body: []byte(`{}`)}}
			executor := NewExecuteScriptExecutor(tokens, dispatcher)
			node := &models.ActionNode{
				NodeType: models.ActionNodeExecuteScript,
				NodeConfig: scriptConfig(t, models.ExecuteScriptNodeConfig{
					Source: "windshift.api.request({ method: '" + tc.method + "', path: '" + tc.path + "' }); return 1;",
				}),
			}
			ctx := newScriptExecutionContext(55)
			if err := executor.Execute(node, ctx, &models.StepResult{}); err != nil {
				t.Fatalf("Execute returned error: %v", err)
			}
			if ctx.ReconciliationRequired != tc.wantReconciled {
				t.Fatalf("ReconciliationRequired = %v, want %v", ctx.ReconciliationRequired, tc.wantReconciled)
			}
		})
	}
}

func TestExecuteScriptExecutor_CustomToStringCannotOutliveWatchdog(t *testing.T) {
	cases := []struct {
		name   string
		source string
	}{
		{name: "thrown object", source: `throw { toString() { while (true) {} } };`},
		{name: "getter exception", source: `return { get value() { throw { toString() { while (true) {} } }; } };`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			executor := NewExecuteScriptExecutor(&fakeScriptTokens{}, &fakeScriptDispatcher{})
			node := &models.ActionNode{
				NodeType: models.ActionNodeExecuteScript,
				NodeConfig: scriptConfig(t, models.ExecuteScriptNodeConfig{
					Source:    tc.source,
					TimeoutMs: 50,
				}),
			}
			start := time.Now()
			err := executor.Execute(node, newScriptExecutionContext(55), &models.StepResult{})
			if err == nil || !strings.Contains(err.Error(), "timed out") {
				t.Fatalf("expected a timeout, got %v", err)
			}
			if elapsed := time.Since(start); elapsed > 5*time.Second {
				t.Fatalf("custom toString hung the worker: %s", elapsed)
			}
		})
	}
}

func TestExecuteScriptExecutor_PersistsWriteMarkerBeforeMutatingDispatch(t *testing.T) {
	tokens := &fakeScriptTokens{token: "crw_marker"}
	marker := &fakeScriptMarker{}
	dispatcher := &fakeScriptDispatcher{response: ScriptAPIResponse{Status: 201, Body: []byte(`{}`)}}
	executor := NewExecuteScriptExecutor(tokens, dispatcher).WithWriteMarker(marker)

	node := &models.ActionNode{
		NodeType: models.ActionNodeExecuteScript,
		NodeConfig: scriptConfig(t, models.ExecuteScriptNodeConfig{
			Source: "windshift.api.request({ method: 'POST', path: '/items/1/comments', body: { content: 'a' } }); windshift.api.request({ method: 'POST', path: '/items/2/comments', body: { content: 'b' } }); return 1;",
		}),
	}
	ctx := newScriptExecutionContext(55)
	ctx.ExecutionLogID = 77
	if err := executor.Execute(node, ctx, &models.StepResult{}); err != nil {
		t.Fatalf("Execute returned error: %v", err)
	}
	if len(marker.calls) != 1 || marker.calls[0] != 77 {
		t.Fatalf("expected exactly one write marker for log 77, got %v", marker.calls)
	}
	if len(dispatcher.calls) != 2 {
		t.Fatalf("expected both mutating calls to dispatch, got %d", len(dispatcher.calls))
	}
}

func TestExecuteScriptExecutor_ReadOnlyScriptSkipsWriteMarker(t *testing.T) {
	tokens := &fakeScriptTokens{token: "crw_marker"}
	marker := &fakeScriptMarker{}
	dispatcher := &fakeScriptDispatcher{response: ScriptAPIResponse{Status: 200, Body: []byte(`{}`)}}
	executor := NewExecuteScriptExecutor(tokens, dispatcher).WithWriteMarker(marker)

	node := &models.ActionNode{
		NodeType: models.ActionNodeExecuteScript,
		NodeConfig: scriptConfig(t, models.ExecuteScriptNodeConfig{
			Source: "windshift.api.request({ method: 'GET', path: '/items/1' }); return 1;",
		}),
	}
	ctx := newScriptExecutionContext(55)
	ctx.ExecutionLogID = 77
	if err := executor.Execute(node, ctx, &models.StepResult{}); err != nil {
		t.Fatalf("Execute returned error: %v", err)
	}
	if len(marker.calls) != 0 {
		t.Fatalf("read-only script must not mark a write, got %v", marker.calls)
	}
}

func TestExecuteScriptExecutor_WriteMarkerFailureFailsClosed(t *testing.T) {
	tokens := &fakeScriptTokens{token: "crw_marker"}
	marker := &fakeScriptMarker{err: errors.New("log store unavailable")}
	dispatcher := &fakeScriptDispatcher{response: ScriptAPIResponse{Status: 201, Body: []byte(`{}`)}}
	executor := NewExecuteScriptExecutor(tokens, dispatcher).WithWriteMarker(marker)

	node := &models.ActionNode{
		NodeType: models.ActionNodeExecuteScript,
		NodeConfig: scriptConfig(t, models.ExecuteScriptNodeConfig{
			Source: "windshift.api.request({ method: 'POST', path: '/items/1/comments', body: { content: 'a' } }); return 1;",
		}),
	}
	ctx := newScriptExecutionContext(55)
	ctx.ExecutionLogID = 77
	err := executor.Execute(node, ctx, &models.StepResult{})
	if err == nil || !strings.Contains(err.Error(), "persist write marker") {
		t.Fatalf("expected marker failure, got %v", err)
	}
	if len(dispatcher.calls) != 0 {
		t.Fatalf("must not dispatch without a persisted marker, got %d calls", len(dispatcher.calls))
	}
}

func TestExecuteScriptExecutor_UncertainMutatingResponseStaysNonReplayable(t *testing.T) {
	cases := []struct {
		name       string
		dispatcher *fakeScriptDispatcher
	}{
		{name: "non-2xx response", dispatcher: &fakeScriptDispatcher{response: ScriptAPIResponse{Status: 500, Body: []byte(`{"error":"boom"}`)}}},
		{name: "transport error", dispatcher: &fakeScriptDispatcher{err: errors.New("connection reset")}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			marker := &fakeScriptMarker{}
			executor := NewExecuteScriptExecutor(&fakeScriptTokens{token: "crw_uncertain"}, tc.dispatcher).WithWriteMarker(marker)
			node := &models.ActionNode{
				NodeType: models.ActionNodeExecuteScript,
				NodeConfig: scriptConfig(t, models.ExecuteScriptNodeConfig{
					Source: "const res = windshift.api.request({ method: 'POST', path: '/items/1/comments', body: { content: 'x' } }); if (!res.ok) { throw new Error('uncertain'); } return 1;",
				}),
			}
			ctx := newScriptExecutionContext(55)
			ctx.ExecutionLogID = 77
			if err := executor.Execute(node, ctx, &models.StepResult{}); err == nil {
				t.Fatal("expected the script to fail")
			}
			if !ctx.ReconciliationRequired {
				t.Fatal("an uncertain mutating response must keep the execution non-replayable")
			}
			if len(marker.calls) != 1 || marker.calls[0] != 77 {
				t.Fatalf("expected the write marker before dispatch, got %v", marker.calls)
			}
		})
	}
}

func TestExecuteScriptExecutor_SharedMarkerAcrossNodesInOneExecution(t *testing.T) {
	tokens := &fakeScriptTokens{token: "crw_multi"}
	marker := &fakeScriptMarker{}
	dispatcher := &fakeScriptDispatcher{response: ScriptAPIResponse{Status: 201, Body: []byte(`{}`)}}
	executor := NewExecuteScriptExecutor(tokens, dispatcher).WithWriteMarker(marker)

	ctx := newScriptExecutionContext(55)
	ctx.ExecutionLogID = 77
	config := scriptConfig(t, models.ExecuteScriptNodeConfig{
		Source: "windshift.api.request({ method: 'POST', path: '/items/1/comments', body: { content: 'x' } }); return 1;",
	})

	// Two separate node executions share one execution log. The second node must
	// reuse the first node's persisted marker instead of re-marking the log.
	for i := 0; i < 2; i++ {
		node := &models.ActionNode{ID: i + 1, NodeType: models.ActionNodeExecuteScript, NodeConfig: config}
		if err := executor.Execute(node, ctx, &models.StepResult{}); err != nil {
			t.Fatalf("node %d failed: %v", i+1, err)
		}
	}
	if len(marker.calls) != 1 || marker.calls[0] != 77 {
		t.Fatalf("expected one shared write marker, got %v", marker.calls)
	}
	if len(dispatcher.calls) != 2 {
		t.Fatalf("expected both nodes to dispatch, got %d", len(dispatcher.calls))
	}
}

func TestStrictScriptOutputRejectsDeepStructures(t *testing.T) {
	deep := map[string]any{}
	cursor := deep
	for i := 0; i < maxScriptResultDepth+2; i++ {
		next := map[string]any{}
		cursor["n"] = next
		cursor = next
	}
	if _, err := toJSONValue(deep, 0); err == nil {
		t.Fatal("expected depth error")
	}
}

func TestExecuteScriptExecutor_MultipleWritesPersistOneMarker(t *testing.T) {
	marker := &fakeScriptMarker{}
	dispatcher := &fakeScriptDispatcher{response: ScriptAPIResponse{Status: 201, Body: []byte(`{}`)}}
	ctx := newScriptExecutionContext(55)
	ctx.ExecutionLogID = 77
	node := &models.ActionNode{NodeType: models.ActionNodeExecuteScript, NodeConfig: scriptConfig(t, models.ExecuteScriptNodeConfig{Source: `for (let i = 0; i < 2; i++) windshift.api.request({method:'POST',path:'/items/1/comments',body:{content:'x'}}); return 1;`})}
	if err := NewExecuteScriptExecutor(&fakeScriptTokens{}, dispatcher).WithWriteMarker(marker).Execute(node, ctx, &models.StepResult{}); err != nil {
		t.Fatal(err)
	}
	if len(marker.calls) != 1 || marker.calls[0] != 77 || len(dispatcher.calls) != 2 {
		t.Fatalf("markers=%v dispatches=%d", marker.calls, len(dispatcher.calls))
	}
}

func TestExecuteScriptExecutor_CannotChangeHostIdentityOrSharedInput(t *testing.T) {
	tokens := &fakeScriptTokens{}
	dispatcher := &fakeScriptDispatcher{response: ScriptAPIResponse{Status: 200, Body: []byte(`{}`)}}
	ctx := newScriptExecutionContext(55)
	ctx.Item = &models.Item{ID: 11, Title: "Original", WorkspaceID: 3}
	node := &models.ActionNode{NodeType: models.ActionNodeExecuteScript, NodeConfig: scriptConfig(t, models.ExecuteScriptNodeConfig{Source: `context.actor_user_id = 1; actor_user_id = 1; context.item.title = 'changed';
windshift.api.request({method:'GET',path:'/items/1',headers:{Authorization:'Bearer script-chosen',Cookie:'session=chosen','X-Forwarded-For':'127.0.0.1'}});
return [typeof fetch,typeof require,typeof process,typeof setTimeout];`})}
	if err := NewExecuteScriptExecutor(tokens, dispatcher).Execute(node, ctx, &models.StepResult{}); err != nil {
		t.Fatal(err)
	}
	if ctx.EffectiveActorID != 55 || ctx.Item.Title != "Original" || len(tokens.mintedFor) != 1 || tokens.mintedFor[0] != 55 {
		t.Fatalf("shared identity/input changed: %#v %v", ctx, tokens.mintedFor)
	}
	if len(dispatcher.bearers) != 1 || dispatcher.bearers[0] != "crw_fake" {
		t.Fatalf("script chose bearer: %v", dispatcher.bearers)
	}
	result, ok := ctx.Variables["script_result"].([]any)
	if !ok || len(result) != 4 {
		t.Fatalf("globals: %#v", ctx.Variables["script_result"])
	}
	for _, value := range result {
		if value != "undefined" {
			t.Fatalf("unexpected host global: %v", result)
		}
	}
}
