//go:build test

package repository

import (
	"reflect"
	"testing"

	"windshift/internal/database"
	"windshift/internal/models"
	"windshift/internal/testutils"
)

func TestSetEscalationRulesPreservesPolicyOnNotificationFailure(t *testing.T) {
	t.Parallel()
	tdb := testutils.CreateTestDB(t, true)
	t.Cleanup(func() { _ = tdb.Close() })
	db := tdb.GetDatabase()
	repo := NewOnCallRepository(db)
	userID := testutils.InsertID(t, db, `INSERT INTO users (email, username, first_name, last_name)
		VALUES ('pager@example.test', 'pager', 'Policy', 'Owner')`)
	teamID, err := NewTeamRepository(db).Create("Support", "", "", "", "", userID)
	if err != nil {
		t.Fatal(err)
	}
	id, err := repo.CreatePolicy(teamID, "Support escalation", "", 1, userID)
	if err != nil {
		t.Fatal(err)
	}
	step := models.EscalationRuleInput{
		StepOrder: 1, TargetType: "user", TargetID: userID,
		NotificationRules: []models.NotificationRuleInput{{NotificationType: "email", RepeatCount: 1}},
	}
	if err := repo.SetEscalationRules(id, []models.EscalationRuleInput{step}); err != nil {
		t.Fatal(err)
	}
	before, err := repo.GetEscalationRules(id)
	if err != nil || len(before) != 1 || len(before[0].NotificationRules) != 1 {
		t.Fatalf("initial rules = %+v, err = %v", before, err)
	}

	// Force a late write failure on either engine after the first step has been replaced.
	if _, err := db.ExecWrite(`CREATE UNIQUE INDEX reject_duplicate_delivery
		ON on_call_notification_rules (escalation_rule_id, notification_type)`); err != nil {
		t.Fatal(err)
	}
	second := step
	second.StepOrder = 2
	second.NotificationRules = []models.NotificationRuleInput{{NotificationType: "in_app"}, {NotificationType: "in_app"}}
	if err := repo.SetEscalationRules(id, []models.EscalationRuleInput{step, second}); !database.IsUniqueConstraintError(err) {
		t.Fatalf("expected a notification uniqueness error, got %v", err)
	}
	after, err := repo.GetEscalationRules(id)
	if err != nil || !reflect.DeepEqual(before, after) {
		t.Fatalf("failed replacement changed rules: before=%+v after=%+v err=%v", before, after, err)
	}
}
