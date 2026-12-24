//go:build test

package llm

import (
	"context"
	"errors"
	"testing"
	"time"

	"windshift/internal/database"
	"windshift/internal/operatorcontrols"
	"windshift/internal/repository"
	"windshift/internal/testutils"
)

func TestOperatorAIRestrictionBlocksResolutionAndFallbackBeforeDatabaseAccess(t *testing.T) {
	controls, err := operatorcontrols.New(operatorcontrols.Policy{Deny: []operatorcontrols.Capability{operatorcontrols.AI, operatorcontrols.AIConnections}})
	if err != nil {
		t.Fatal(err)
	}
	boundary := &scriptedClient{}
	manager := NewConnectionManager(database.WithOperatorControls(nil, controls), nil, boundary)
	_, err = manager.Resolve(0)
	var denied *operatorcontrols.DeniedError
	if !errors.As(err, &denied) || denied.Capability != operatorcontrols.AI {
		t.Fatalf("disabled resolution: %v", err)
	}
	client := WithOperatorControls(boundary, controls, "model")
	if client.Available() {
		t.Fatal("disabled client advertised availability")
	}
	_, err = client.Complete(context.Background(), CompletionRequest{})
	if !errors.As(err, &denied) || denied.Capability != operatorcontrols.AI || len(boundary.requests) != 0 {
		t.Fatalf("disabled fallback called upstream: %v requests=%d", err, len(boundary.requests))
	}
	_, err = manager.CreateConnection(CreateConnectionRequest{})
	if !errors.As(err, &denied) || denied.Capability != operatorcontrols.AIConnections {
		t.Fatalf("connection mutation accepted: %v", err)
	}
}

func TestOperatorAIBudgetChargesEveryCallAndClampsOutput(t *testing.T) {
	db := testutils.CreateTestDB(t, true)
	policy := operatorcontrols.Policy{Limits: operatorcontrols.Limits{AITokensPerDay: 10000}, AI: &operatorcontrols.AIPolicy{AllowedModels: []string{"qualified"}, MaxOutputTokens: 100, CallTokenReservation: 10000}}
	controls, err := operatorcontrols.NewWithClock(policy, repository.NewOperatorUsageRepository(db.Database), func() time.Time { return time.Unix(1800000000, 0) })
	if err != nil {
		t.Fatal(err)
	}
	boundary := &scriptedClient{responses: []*CompletionResponse{{Usage: Usage{PromptTokens: 9900, CompletionTokens: 100, TotalTokens: 10000}}}}
	client := WithOperatorControls(boundary, controls, "qualified")
	if _, err := client.Complete(context.Background(), CompletionRequest{MaxTokens: 999}); err != nil {
		t.Fatal(err)
	}
	if len(boundary.requests) != 1 || boundary.requests[0].MaxTokens != 100 {
		t.Fatalf("output cap not applied: %#v", boundary.requests)
	}
	_, err = client.Complete(context.Background(), CompletionRequest{})
	var limited *operatorcontrols.LimitError
	if !errors.As(err, &limited) || limited.Resource != "ai_tokens" || len(boundary.requests) != 1 {
		t.Fatalf("allowance bypassed: err=%v requests=%d", err, len(boundary.requests))
	}
	if used, err := controls.Used(context.Background(), "ai_tokens", 24*time.Hour); err != nil || used != 10000 {
		t.Fatalf("usage=%d err=%v", used, err)
	}
}

func TestOperatorAIUnknownUsageRetainsReservationAndModelDenialIsFree(t *testing.T) {
	db := testutils.CreateTestDB(t, true)
	policy := operatorcontrols.Policy{Limits: operatorcontrols.Limits{AITokensPerDay: 10000}, AI: &operatorcontrols.AIPolicy{AllowedModels: []string{"qualified"}, MaxOutputTokens: 100, CallTokenReservation: 10000}}
	controls, err := operatorcontrols.NewWithClock(policy, repository.NewOperatorUsageRepository(db.Database), func() time.Time { return time.Unix(1800000000, 0) })
	if err != nil {
		t.Fatal(err)
	}
	boundary := &scriptedClient{}
	_, err = WithOperatorControls(boundary, controls, "forbidden").Complete(context.Background(), CompletionRequest{})
	var denied *operatorcontrols.DeniedError
	if !errors.As(err, &denied) || len(boundary.requests) != 0 {
		t.Fatalf("forbidden model called upstream: %v", err)
	}
	client := WithOperatorControls(boundary, controls, "qualified")
	if _, err := client.Complete(context.Background(), CompletionRequest{}); err != nil {
		t.Fatal(err)
	}
	if used, err := controls.Used(context.Background(), "ai_tokens", 24*time.Hour); err != nil || used != 10000 {
		t.Fatalf("unknown usage credited: used=%d err=%v", used, err)
	}
}

func TestOperatorAIHealthProbeCannotBypassBudget(t *testing.T) {
	db := testutils.CreateTestDB(t, true)
	policy := operatorcontrols.Policy{Limits: operatorcontrols.Limits{AITokensPerDay: 10000}, AI: &operatorcontrols.AIPolicy{AllowedModels: []string{"qualified"}, MaxOutputTokens: 100, CallTokenReservation: 10000}}
	controls, err := operatorcontrols.New(policy, repository.NewOperatorUsageRepository(db.Database))
	if err != nil {
		t.Fatal(err)
	}
	boundary := &scriptedClient{}
	client := WithOperatorControls(boundary, controls, "qualified")
	if err := client.Health(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(boundary.requests) != 1 {
		t.Fatalf("health did not use metered completion: %d calls", len(boundary.requests))
	}
	err = client.Health(context.Background())
	var limited *operatorcontrols.LimitError
	if !errors.As(err, &limited) || limited.Resource != "ai_tokens" || len(boundary.requests) != 1 {
		t.Fatalf("health bypassed budget: %v calls=%d", err, len(boundary.requests))
	}
}
