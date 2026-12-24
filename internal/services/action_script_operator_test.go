//go:build test

package services

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"windshift/internal/database"
	"windshift/internal/models"
	"windshift/internal/operatorcontrols"
)

type operatorScriptTokens struct {
	created, revoked int
	onCreate         func()
}

func (m *operatorScriptTokens) CreateToken(_ int, _ models.APITokenCreate) (*models.APITokenResponse, error) {
	m.created++
	if m.onCreate != nil {
		m.onCreate()
	}
	return &models.APITokenResponse{Token: "test-token", APIToken: models.APIToken{ID: 1}}, nil
}

func TestActionScriptOperatorCancellationDuringMintPreventsDispatch(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	dispatched := 0
	svc, controls, tokens := operatorScriptService(t, operatorcontrols.Policy{Limits: operatorcontrols.Limits{ConcurrentScripts: 1}}, operatorScriptDispatch(func(context.Context, string, ScriptAPIRequest) (ScriptAPIResponse, error) {
		dispatched++
		return ScriptAPIResponse{Status: 200}, nil
	}))
	tokens.onCreate = cancel
	err := svc.executeNode(operatorScriptNode(t, `return windshift.api.request({method:"GET",path:"/items"})`, 0), &models.ExecutionContext{Context: ctx, EffectiveActorID: 1}, &models.StepResult{})
	if !errors.Is(err, context.Canceled) || dispatched != 0 {
		t.Fatalf("dispatch after cancellation: calls=%d err=%v", dispatched, err)
	}
	if tokens.created != 1 || tokens.revoked != 1 {
		t.Fatalf("token lifecycle: %+v", tokens)
	}
	value, err := NewScriptEngine(controls).Execute(context.Background(), "true", nil, 0)
	if err != nil || value != true {
		t.Fatalf("cancellation leaked permit: %v, %v", value, err)
	}
}
func (m *operatorScriptTokens) RevokeToken(_, _ int) error { m.revoked++; return nil }

type operatorScriptDispatch func(context.Context, string, ScriptAPIRequest) (ScriptAPIResponse, error)

func (f operatorScriptDispatch) Dispatch(ctx context.Context, token string, req ScriptAPIRequest) (ScriptAPIResponse, error) {
	return f(ctx, token, req)
}

func operatorScriptNode(t *testing.T, source string, timeout int) *models.ActionNode {
	t.Helper()
	config, err := json.Marshal(models.ExecuteScriptNodeConfig{Source: source, TimeoutMs: timeout})
	if err != nil {
		t.Fatal(err)
	}
	return &models.ActionNode{NodeType: models.ActionNodeExecuteScript, NodeConfig: string(config)}
}

func operatorScriptService(t *testing.T, policy operatorcontrols.Policy, dispatch operatorScriptDispatch) (*ActionService, *operatorcontrols.Controls, *operatorScriptTokens) {
	t.Helper()
	controls, err := operatorcontrols.New(policy)
	if err != nil {
		t.Fatal(err)
	}
	tokens := &operatorScriptTokens{}
	svc := &ActionService{db: database.WithOperatorControls(nil, controls)}
	svc.RegisterNodeExecutor(NewExecuteScriptExecutor(tokens, dispatch))
	return svc, controls, tokens
}

func TestActionScriptOperatorTimeout(t *testing.T) {
	svc, controls, tokens := operatorScriptService(t, operatorcontrols.Policy{Limits: operatorcontrols.Limits{ScriptTimeoutMS: 5, ConcurrentScripts: 1}}, operatorScriptDispatch(func(context.Context, string, ScriptAPIRequest) (ScriptAPIResponse, error) {
		t.Fatal("unexpected dispatch")
		return ScriptAPIResponse{}, nil
	}))
	err := svc.executeNode(operatorScriptNode(t, "while (true) {}", 50), &models.ExecutionContext{EffectiveActorID: 1}, &models.StepResult{})
	if err == nil || err.Error() != "execute_script: timed out after 5ms" {
		t.Fatalf("ceiling bypassed: %v", err)
	}
	value, err := NewScriptEngine(controls).Execute(context.Background(), "true", nil, 0)
	if err != nil || value != true {
		t.Fatalf("permit leaked: %v, %v", value, err)
	}
	if tokens.created != 0 {
		t.Fatal("pure script minted a token")
	}
}

func TestActionScriptOperatorSharedAdmission(t *testing.T) {
	entered, finish := make(chan struct{}), make(chan struct{})
	svc, controls, tokens := operatorScriptService(t, operatorcontrols.Policy{Limits: operatorcontrols.Limits{ConcurrentScripts: 1}}, operatorScriptDispatch(func(ctx context.Context, _ string, _ ScriptAPIRequest) (ScriptAPIResponse, error) {
		close(entered)
		select {
		case <-finish:
			return ScriptAPIResponse{Status: 200, Body: []byte(`true`)}, nil
		case <-ctx.Done():
			return ScriptAPIResponse{}, ctx.Err()
		}
	}))
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	result := make(chan error, 1)
	node := operatorScriptNode(t, `return windshift.api.request({method:"GET",path:"/items"}).body`, 5000)
	go func() {
		result <- svc.executeNode(node, &models.ExecutionContext{Context: ctx, EffectiveActorID: 1}, &models.StepResult{})
	}()
	select {
	case <-entered:
	case err := <-result:
		t.Fatalf("script did not dispatch: %v", err)
	}
	_, conditionErr := NewScriptEngine(controls).Execute(context.Background(), "true", nil, 0)
	actionErr := svc.executeNode(operatorScriptNode(t, "return true", 0), &models.ExecutionContext{EffectiveActorID: 1}, &models.StepResult{})
	close(finish)
	if err := <-result; err != nil {
		t.Fatal(err)
	}
	for _, err := range []error{conditionErr, actionErr} {
		var limit *operatorcontrols.LimitError
		if !errors.As(err, &limit) || limit.Resource != "scripts" || limit.Status() != 429 {
			t.Errorf("shared admission bypassed: %v", err)
		}
	}
	if tokens.created != 1 || tokens.revoked != 1 {
		t.Fatalf("token lifecycle: %+v", tokens)
	}
	value, err := NewScriptEngine(controls).Execute(context.Background(), "true", nil, 0)
	if err != nil || value != true {
		t.Fatalf("permit leaked: %v, %v", value, err)
	}
	release, err := controls.Acquire(context.Background(), "scripts", 1)
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	err = svc.executeNode(operatorScriptNode(t, "return true", 0), &models.ExecutionContext{EffectiveActorID: 1}, &models.StepResult{})
	var limit *operatorcontrols.LimitError
	if !errors.As(err, &limit) {
		t.Fatalf("existing reservation ignored: %v", err)
	}
}

func TestActionScriptOperatorDenialAtExecutor(t *testing.T) {
	svc, _, tokens := operatorScriptService(t, operatorcontrols.Policy{Deny: []operatorcontrols.Capability{operatorcontrols.Scripts}}, operatorScriptDispatch(func(context.Context, string, ScriptAPIRequest) (ScriptAPIResponse, error) {
		t.Fatal("denied script dispatched")
		return ScriptAPIResponse{}, nil
	}))
	executor, _ := svc.lookupNodeExecutor(models.ActionNodeExecuteScript)
	err := executor.Execute(operatorScriptNode(t, "return true", 0), &models.ExecutionContext{EffectiveActorID: 1}, &models.StepResult{})
	var denied *operatorcontrols.DeniedError
	if !errors.As(err, &denied) || denied.Capability != operatorcontrols.Scripts {
		t.Fatalf("executor bypassed denial: %v", err)
	}
	if tokens.created != 0 {
		t.Fatal("denied script minted token")
	}
}

func TestActionScriptOperatorDeadlineAndCleanup(t *testing.T) {
	for _, scenario := range []string{"deadline", "cancel", "error", "unrestricted"} {
		t.Run(scenario, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			policy := operatorcontrols.Policy{Limits: operatorcontrols.Limits{ConcurrentScripts: 1, ScriptTimeoutMS: 50}}
			if scenario == "unrestricted" {
				policy = operatorcontrols.Policy{}
			}
			var remaining time.Duration
			svc, controls, tokens := operatorScriptService(t, policy, operatorScriptDispatch(func(callCtx context.Context, _ string, _ ScriptAPIRequest) (ScriptAPIResponse, error) {
				deadline, ok := callCtx.Deadline()
				if !ok {
					t.Error("missing bridge deadline")
				}
				remaining = time.Until(deadline)
				switch scenario {
				case "cancel":
					cancel()
					<-callCtx.Done()
					return ScriptAPIResponse{}, callCtx.Err()
				case "deadline":
					<-callCtx.Done()
					return ScriptAPIResponse{}, callCtx.Err()
				case "error":
					return ScriptAPIResponse{}, errors.New("dispatch failed")
				default:
					return ScriptAPIResponse{Status: 200, Body: []byte(`true`)}, nil
				}
			}))
			err := svc.executeNode(operatorScriptNode(t, `return windshift.api.request({method:"GET",path:"/items"}).body`, 200), &models.ExecutionContext{Context: ctx, EffectiveActorID: 1}, &models.StepResult{})
			if scenario == "unrestricted" {
				if err != nil || remaining <= 50*time.Millisecond {
					t.Fatalf("self-managed budget changed: %v, %v", remaining, err)
				}
			} else if err == nil || remaining > 50*time.Millisecond {
				t.Fatalf("deadline/error not propagated: %v, %v", remaining, err)
			}
			if tokens.created != 1 || tokens.revoked != 1 {
				t.Fatalf("token lifecycle: %+v", tokens)
			}
			value, err := NewScriptEngine(controls).Execute(context.Background(), "true", nil, 0)
			if err != nil || value != true {
				t.Fatalf("permit leaked: %v, %v", value, err)
			}
		})
	}
}
