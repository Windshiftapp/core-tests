//go:build test

package services

import (
	"testing"
	"time"

	"windshift/internal/models"
	"windshift/internal/testutils"
)

// TestSubstituteVariables_HourOffsetMatchesAcrossSources pins that an hour
// offset keeps the requested hours regardless of where the date came from. An
// item date read from the repository arrives as time.Time, while the same date
// in a trigger context is a normalized YYYY-MM-DD string.
func TestSubstituteVariables_HourOffsetMatchesAcrossSources(t *testing.T) {
	tdb := testutils.CreateTestDB(t, true)
	t.Cleanup(func() { _ = tdb.Close() })
	data := tdb.SeedTestData(t)
	db := tdb.GetDatabase()

	dueDate := time.Date(2026, time.March, 5, 0, 0, 0, 0, time.UTC)
	itemID, err := CreateItem(db, ItemCreationParams{
		WorkspaceID: data.WorkspaceID,
		Title:       "hour offset item",
		StatusID:    &data.StatusID,
		CreatorID:   &data.UserID,
		DueDate:     &dueDate,
	})
	if err != nil {
		t.Fatalf("create item: %v", err)
	}

	service := NewActionService(db, DefaultActionServiceConfig(), nil)
	t.Cleanup(service.Stop)

	event := &models.ActionEvent{
		ItemID:      int(itemID),
		WorkspaceID: data.WorkspaceID,
		NewValues:   map[string]any{"due_date": dueDate},
	}
	ctx := &models.ExecutionContext{Event: event, Variables: map[string]any{}}
	applyActionEventValues(ctx, event)

	fromItem := service.substituteVariables("{{item.due_date+4h}}", ctx)
	fromTrigger := service.substituteVariables("{{trigger.new_due_date+4h}}", ctx)
	if fromItem != fromTrigger {
		t.Fatalf("item date = %q, trigger date = %q, want the same result", fromItem, fromTrigger)
	}
	if want := "2026-03-05T04:00:00Z"; fromItem != want {
		t.Fatalf("hour offset = %q, want %q", fromItem, want)
	}

	// Day offsets land on midnight, which still renders as a calendar date so
	// date fields and date custom fields accept it.
	for _, tmpl := range []string{"{{item.due_date+2d}}", "{{trigger.new_due_date+2d}}"} {
		if got := service.substituteVariables(tmpl, ctx); got != "2026-03-07" {
			t.Fatalf("%s = %q, want 2026-03-07", tmpl, got)
		}
	}
}
