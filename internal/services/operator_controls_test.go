//go:build test

package services

import (
	"context"
	"errors"
	"strings"
	"testing"

	"windshift/internal/database"
	"windshift/internal/operatorcontrols"
	"windshift/internal/testutils"
)

func TestOperatorControlsDenyStoredScriptConditionBeforeExecution(t *testing.T) {
	controls, err := operatorcontrols.New(operatorcontrols.Policy{Deny: []operatorcontrols.Capability{operatorcontrols.Scripts}})
	if err != nil {
		t.Fatal(err)
	}
	service := NewConditionService(database.WithOperatorControls(nil, controls), nil, NewScriptEngine())
	allowed, err := service.evaluateScript(context.Background(), `{"script":"true"}`, 1, nil)
	var denied *operatorcontrols.DeniedError
	if allowed || !errors.As(err, &denied) || denied.Capability != operatorcontrols.Scripts {
		t.Fatalf("stored script bypassed operator policy: allowed=%v err=%v", allowed, err)
	}
}

func TestOperatorScriptBlockerInventoryUsesProductionSchema(t *testing.T) {
	db := testutils.CreateTestDB(t, true)
	controls, err := operatorcontrols.New(operatorcontrols.Policy{Deny: []operatorcontrols.Capability{operatorcontrols.Scripts}})
	if err != nil {
		t.Fatal(err)
	}
	status, err := NewOperatorControlsService(database.WithOperatorControls(db.Database, controls)).Status(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if status.BlockedDefinitions == nil || len(status.BlockedDefinitions) != 0 || status.BlockedDefinitionsTruncated || len(status.Policy.Deny) != 1 || status.Policy.Deny[0] != operatorcontrols.Scripts {
		t.Fatalf("status=%#v", status)
	}
}

func TestOperatorScriptTimeoutCeilingAndAdmissionRelease(t *testing.T) {
	controls, err := operatorcontrols.New(operatorcontrols.Policy{Limits: operatorcontrols.Limits{ConcurrentScripts: 1, ScriptTimeoutMS: 1}})
	if err != nil {
		t.Fatal(err)
	}
	engine := NewScriptEngine(controls)
	release, err := controls.Acquire(context.Background(), "scripts", 1)
	if err != nil {
		t.Fatal(err)
	}
	_, err = engine.Execute(context.Background(), "true", nil, 0)
	var limited *operatorcontrols.LimitError
	if !errors.As(err, &limited) || limited.Resource != "scripts" {
		t.Fatalf("concurrent script accepted: %v", err)
	}
	release()
	_, err = engine.Execute(context.Background(), "while(true) {}", nil, 100000)
	if err == nil || !strings.Contains(err.Error(), "timed out after 1ms") {
		t.Fatalf("timeout ceiling ignored: %v", err)
	}
	result, err := engine.Execute(context.Background(), "true", nil, 0)
	if err != nil || result != true {
		t.Fatalf("permit leaked after timeout: result=%v err=%v", result, err)
	}
}

func TestOperatorConditionScriptBudgetIncludesResultAndErrorConversion(t *testing.T) {
	controls, err := operatorcontrols.New(operatorcontrols.Policy{Limits: operatorcontrols.Limits{ConcurrentScripts: 1, ScriptTimeoutMS: 1}})
	if err != nil {
		t.Fatal(err)
	}
	engine := NewScriptEngine(controls)
	for _, script := range []string{
		`({ get value() { const end = Date.now() + 50; while (Date.now() < end) {} return true; } })`,
		`throw { toString() { const end = Date.now() + 50; while (Date.now() < end) {} return "late error"; } }`,
	} {
		_, err := engine.Execute(context.Background(), script, nil, 5000)
		if err == nil || err.Error() != "script execution timed out after 1ms" {
			t.Errorf("conversion bypassed budget: %v", err)
		}
		value, err := engine.Execute(context.Background(), "true", nil, 0)
		if err != nil || value != true {
			t.Fatalf("conversion leaked permit: %v, %v", value, err)
		}
	}
}
