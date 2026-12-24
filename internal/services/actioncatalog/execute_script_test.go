//go:build test

package actioncatalog_test

import (
	"strings"
	"testing"

	"windshift/internal/models"
	"windshift/internal/services/actioncatalog"
)

func TestExecuteScriptCatalogRegistration(t *testing.T) {
	meta := actioncatalog.Default().Node(models.ActionNodeExecuteScript)
	if meta == nil || meta.ConfigSchema == nil {
		t.Fatal("execute_script must be registered with a config schema")
	}
}

func TestValidateExecuteScriptSource(t *testing.T) {
	cat := actioncatalog.Default()
	base := actioncatalog.ActionDefinition{
		Name: "script", TriggerType: models.ActionTriggerManual, TriggerConfig: "{}",
		Nodes: []models.ActionNode{
			{ID: 1, NodeType: models.ActionNodeTrigger, NodeConfig: "{}"},
			{ID: 2, NodeType: models.ActionNodeExecuteScript, NodeConfig: `{"source":"return 1;"}`},
		},
		Edges: []models.ActionEdge{{SourceNodeID: 1, TargetNodeID: 2, EdgeType: "default"}},
	}
	if errs := actioncatalog.Validate(cat, base, 0, nil); len(errs) != 0 {
		t.Fatalf("valid script: %v", errs)
	}
	cases := []struct{ name, config, wantMessage string }{
		{"empty source", `{"source":"   "}`, "source is required"},
		{"syntax error", `{"source":"return (;"}`, "syntax error"},
		{"oversized source", `{"source":"` + strings.Repeat("a", 10241) + `"}`, "exceeds 10240 bytes"},
		{"invalid output variable", `{"source":"return 1;","output_variable":"1bad"}`, "not a valid identifier"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			def := base
			def.Nodes = []models.ActionNode{{ID: 1, NodeType: models.ActionNodeTrigger, NodeConfig: "{}"},
				{ID: 2, NodeType: models.ActionNodeExecuteScript, NodeConfig: tc.config}}
			errs := actioncatalog.Validate(cat, def, 0, nil)
			if !errs.Has(actioncatalog.CodeInvalidConfig) {
				t.Fatalf("expected invalid_config, got %v", errs)
			}
			found := false
			for _, validation := range errs {
				if strings.Contains(validation.Message, tc.wantMessage) {
					found = true
				}
			}
			if !found {
				t.Fatalf("expected %q, got %v", tc.wantMessage, errs)
			}
		})
	}
}
