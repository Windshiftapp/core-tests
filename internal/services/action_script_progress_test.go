//go:build test

package services

import (
	"strings"
	"testing"

	"windshift/internal/models"
)

func TestExecuteScriptFailureRetainsPartialProgress(t *testing.T) {
	dispatcher := &fakeScriptDispatcher{response: ScriptAPIResponse{Status: 201, Body: []byte(`{}`)}}
	executor := NewExecuteScriptExecutor(&fakeScriptTokens{}, dispatcher)
	node := &models.ActionNode{NodeType: models.ActionNodeExecuteScript, NodeConfig: scriptConfig(t, models.ExecuteScriptNodeConfig{
		Source: `windshift.api.request({method:'POST',path:'/items/1/comments',body:{content:'x'}}); console.log('write committed'); throw new Error('after write');`,
	})}
	ctx, step := newScriptExecutionContext(55), &models.StepResult{}
	err := executor.Execute(node, ctx, step)
	if err == nil || !strings.Contains(err.Error(), "after write") {
		t.Fatalf("runtime error = %v", err)
	}
	if !ctx.ReconciliationRequired {
		t.Fatal("partial write not marked for reconciliation")
	}
	if step.Output["api_calls"] != 1 {
		t.Fatalf("lost API progress: %#v", step.Output)
	}
	console, _ := step.Output["console"].([]string)
	if len(console) != 1 || !strings.Contains(console[0], "write committed") {
		t.Fatalf("lost console progress: %#v", step.Output)
	}
	if _, ok := step.Output["result"]; ok {
		t.Fatal("failed script published a result")
	}
	if _, ok := ctx.Variables["script_result"]; ok {
		t.Fatal("failed script published a downstream variable")
	}
}
