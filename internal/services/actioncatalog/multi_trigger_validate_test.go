package actioncatalog_test

import (
	"testing"

	"windshift/internal/models"
	"windshift/internal/services/actioncatalog"
)

func multiTriggerDefinition(triggers []models.ActionTrigger) actioncatalog.ActionDefinition {
	return actioncatalog.ActionDefinition{
		Name:     "multi trigger",
		Triggers: triggers,
		Nodes: []models.ActionNode{
			{ID: 1, NodeType: models.ActionNodeTrigger, NodeConfig: "{}"},
			{ID: 2, NodeType: models.ActionNodeAddComment, NodeConfig: `{"content":"hi","is_private":false}`},
		},
		Edges: []models.ActionEdge{{SourceNodeID: 1, TargetNodeID: 2, EdgeType: "default"}},
	}
}

func TestValidateAcceptsOrderedTriggers(t *testing.T) {
	cat := actioncatalog.Default()
	def := multiTriggerDefinition([]models.ActionTrigger{
		{Position: 0, TriggerType: models.ActionTriggerSCMPRLinked, TriggerConfig: "{}"},
		{Position: 1, TriggerType: models.ActionTriggerSCMPRHeadUpdated, TriggerConfig: "{}"},
	})
	if errs := actioncatalog.Validate(cat, def, 0, nil); len(errs) > 0 {
		t.Fatalf("Validate = %+v, want no errors", errs)
	}
}

func TestValidateRejectsUnknownTriggerInList(t *testing.T) {
	cat := actioncatalog.Default()
	def := multiTriggerDefinition([]models.ActionTrigger{
		{Position: 0, TriggerType: models.ActionTriggerSCMPRLinked, TriggerConfig: "{}"},
		{Position: 1, TriggerType: models.ActionTriggerType("does_not_exist"), TriggerConfig: "{}"},
	})
	errs := actioncatalog.Validate(cat, def, 0, nil)
	if !errs.Has(actioncatalog.CodeUnknownTriggerType) {
		t.Fatalf("Validate = %+v, want %q", errs, actioncatalog.CodeUnknownTriggerType)
	}
	for _, validation := range errs {
		if validation.Code == actioncatalog.CodeUnknownTriggerType && validation.Path != "triggers[1].trigger_type" {
			t.Fatalf("unknown trigger path = %q, want triggers[1].trigger_type", validation.Path)
		}
	}
}

func TestValidateRejectsInvalidConfigInList(t *testing.T) {
	cat := actioncatalog.Default()
	def := multiTriggerDefinition([]models.ActionTrigger{
		{Position: 0, TriggerType: models.ActionTriggerSCMPRLinked, TriggerConfig: "{}"},
		{Position: 1, TriggerType: models.ActionTriggerItemInactive, TriggerConfig: `{"inactive_hours": 0}`},
	})
	errs := actioncatalog.Validate(cat, def, 0, nil)
	if !errs.Has(actioncatalog.CodeInvalidConfig) {
		t.Fatalf("Validate = %+v, want %q", errs, actioncatalog.CodeInvalidConfig)
	}
	for _, validation := range errs {
		if validation.Code == actioncatalog.CodeInvalidConfig && validation.Path != "triggers[1].trigger_config" {
			t.Fatalf("invalid config path = %q, want triggers[1].trigger_config", validation.Path)
		}
	}
}

func TestValidateLegacySingleTriggerPathsUnchanged(t *testing.T) {
	cat := actioncatalog.Default()
	def := multiTriggerDefinition(nil)
	def.TriggerType = models.ActionTriggerItemInactive
	def.TriggerConfig = `{"inactive_hours": 0}`
	errs := actioncatalog.Validate(cat, def, 0, nil)
	if !errs.Has(actioncatalog.CodeInvalidConfig) {
		t.Fatalf("Validate = %+v, want %q", errs, actioncatalog.CodeInvalidConfig)
	}
	for _, validation := range errs {
		if validation.Code == actioncatalog.CodeInvalidConfig && validation.Path != "trigger_config" {
			t.Fatalf("legacy invalid config path = %q, want trigger_config", validation.Path)
		}
	}
}

func TestCatalogRegistersPRHeadUpdatedTrigger(t *testing.T) {
	cat := actioncatalog.Default()
	if meta := cat.Trigger(models.ActionTriggerSCMPRHeadUpdated); meta == nil {
		t.Fatal("scm_pr_head_updated is not registered in the action catalog")
	}
}
