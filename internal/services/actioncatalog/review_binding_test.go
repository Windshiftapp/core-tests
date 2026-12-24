package actioncatalog_test

import (
	"encoding/json"
	"testing"

	"windshift/internal/models"
	"windshift/internal/services/actioncatalog"
)

type fakeCodingAgents map[int]bool

func (f fakeCodingAgents) HasCapability(int, int) bool { return true }
func (f fakeCodingAgents) HasReadyCodingAgent(_ int, bindingID int) bool {
	return f[bindingID]
}

func reviewDefinition(bindingID int) actioncatalog.ActionDefinition {
	config, _ := json.Marshal(models.RunCodingAgentNodeConfig{BindingID: bindingID})
	return actioncatalog.ActionDefinition{
		Name:        "Review linked PRs",
		TriggerType: models.ActionTriggerSCMPRHeadUpdated,
		Nodes: []models.ActionNode{
			{ID: 1, NodeType: models.ActionNodeTrigger, NodeConfig: "{}"},
			{ID: 2, NodeType: models.ActionNodeRunCodingAgent, NodeConfig: string(config)},
		},
		Edges: []models.ActionEdge{{SourceNodeID: 1, TargetNodeID: 2, EdgeType: "default"}},
	}
}

func TestValidateRunCodingAgentBinding(t *testing.T) {
	cat := actioncatalog.Default()
	resolver := fakeCodingAgents{12: true}

	if errs := actioncatalog.Validate(cat, reviewDefinition(12), 1, resolver); len(errs) != 0 {
		t.Fatalf("ready binding rejected: %+v", errs)
	}
	if errs := actioncatalog.Validate(cat, reviewDefinition(0), 1, resolver); !errs.Has(actioncatalog.CodeBindingRequired) {
		t.Fatalf("missing binding errors = %+v, want %q", errs, actioncatalog.CodeBindingRequired)
	}
	if errs := actioncatalog.Validate(cat, reviewDefinition(99), 1, resolver); !errs.Has(actioncatalog.CodeUnknownBinding) {
		t.Fatalf("unknown binding errors = %+v, want %q", errs, actioncatalog.CodeUnknownBinding)
	}
}
