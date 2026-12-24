//go:build test

package repository

import (
	"testing"
	"time"

	"windshift/internal/testutils"
)

func TestOnCallLeaveUsesActiveCalendarDates(t *testing.T) {
	t.Parallel()
	db := testutils.CreateTestDB(t, false)
	defer db.Close()
	userID := db.SeedTestData(t).UserID
	teamID, err := NewTeamRepository(db.GetDatabase()).Create("Coverage", "", "", "", "", userID)
	if err != nil {
		t.Fatal(err)
	}
	date := time.Date(2026, 7, 18, 0, 0, 0, 0, time.UTC)
	leave := NewLeaveRepository(db.GetDatabase())
	for _, active := range []bool{false, true} {
		if _, err := db.ExecWrite(`
			INSERT INTO user_leave_periods (user_id, start_date, end_date, is_active)
			VALUES (?, ?, ?, ?)`, userID, date, date, active); err != nil {
			t.Fatal(err)
		}
		absences, err := leave.OnCallLeave(teamID, date.Format(time.DateOnly), []int{userID})
		if err != nil {
			t.Fatal(err)
		}
		if sub, away := absences[userID]; away != active || sub != nil {
			t.Fatalf("active=%v: got away=%v, substitute=%+v", active, away, sub)
		}
	}
}
