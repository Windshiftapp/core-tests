//go:build test

package repository

import (
	"maps"
	"testing"

	"windshift/internal/models"
	"windshift/internal/testutils"
)

func TestEnsureDefaultNotificationRulesMatchFreshSeed(t *testing.T) {
	t.Parallel()
	tdb := testutils.CreateTestDB(t, true)
	if tdb.Engine == "sqlite" {
		t.Cleanup(func() { _ = tdb.Close() })
	}
	repo := NewNotificationSettingsRepository(tdb.DB)
	readRules := func() (int, map[string][4]bool) {
		t.Helper()
		settings, err := repo.ListAll()
		if err != nil || len(settings) != 1 {
			t.Fatalf("default settings = %+v, %v", settings, err)
		}
		actual := make(map[string][4]bool)
		for _, rule := range settings[0].EventRules {
			if !rule.IsEnabled {
				t.Fatalf("default rule is disabled: %+v", rule)
			}
			actual[rule.EventType] = [4]bool{rule.NotifyAssignee, rule.NotifyCreator, rule.NotifyWatchers, rule.NotifyWorkspaceAdmins}
		}
		return settings[0].ID, actual
	}
	id, fresh := readRules()
	if !fresh[models.EventCommentCreated][2] || len(fresh) != 3 {
		t.Fatalf("fresh rules = %v, want three defaults including comment watchers", fresh)
	}
	if err := repo.Delete(id); err != nil {
		t.Fatal(err)
	}
	if err := repo.EnsureDefault(); err != nil {
		t.Fatal(err)
	}
	id, repaired := readRules()
	if !maps.Equal(repaired, fresh) {
		t.Fatalf("startup repair rules = %v, want fresh defaults %v", repaired, fresh)
	}
	if _, err := tdb.Exec(`UPDATE notification_event_rules SET notify_watchers = false WHERE notification_setting_id = ? AND event_type = ?`, id, models.EventCommentCreated); err != nil {
		t.Fatal(err)
	}
	if err := repo.EnsureDefault(); err != nil {
		t.Fatal(err)
	}
	_, customized := readRules()
	if customized[models.EventCommentCreated][2] {
		t.Fatal("startup repair overwrote a customized scheme")
	}
}
