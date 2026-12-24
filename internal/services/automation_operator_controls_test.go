//go:build test

package services

import (
	"context"
	"errors"
	"testing"
	"time"

	"windshift/internal/database"
	"windshift/internal/models"
	"windshift/internal/operatorcontrols"
	"windshift/internal/repository"
	"windshift/internal/repository/actionutil"
	"windshift/internal/testutils"
)

func TestOperatorAutomationSmallAllowanceChargesOnlyDispatchedSteps(t *testing.T) {
	db := testutils.CreateTestDB(t, true)
	controls, err := operatorcontrols.NewWithClock(operatorcontrols.Policy{Limits: operatorcontrols.Limits{AutomationStepsPerDay: 2}}, repository.NewOperatorUsageRepository(db.Database), func() time.Time { return time.Unix(1800000000, 0) })
	if err != nil {
		t.Fatal(err)
	}
	admit := automationStepAdmission(database.WithOperatorControls(db.Database, controls))
	nodes := []models.ActionNode{{ID: 1, NodeType: models.ActionNodeType("test")}, {ID: 2, NodeType: models.ActionNodeType("test")}, {ID: 3, NodeType: models.ActionNodeType("test")}}
	dispatched := 0
	run, err := actionutil.RunFlow(context.Background(), nodes, []models.ActionEdge{}, actionutil.FlowOptions{AdmitStep: admit}, func(_ *models.ActionNode, _ *models.StepResult, _ func(int)) error { dispatched++; return nil })
	var limited *operatorcontrols.LimitError
	if !errors.As(err, &limited) || limited.Resource != "automation_steps" || dispatched != 2 || len(run.Steps) != 3 || run.Steps[2].Status != models.ActionStatusFailed {
		t.Fatalf("dispatched=%d run=%#v err=%v", dispatched, run, err)
	}
	if used, err := controls.Used(context.Background(), "automation_steps", 24*time.Hour); err != nil || used != 2 {
		t.Fatalf("used=%d err=%v", used, err)
	}
}
