//go:build test

package services_test

import (
	"slices"
	"testing"
	"time"

	"windshift/internal/models"
	"windshift/internal/repository"
	"windshift/internal/services"
	"windshift/internal/testutils"
	"windshift/internal/testutils/factory"
)

func TestCurrentOnCallForScheduleHonorsLeave(t *testing.T) {
	t.Parallel()
	tdb := testutils.CreateTestDB(t, false)
	defer tdb.Close()
	db := tdb.GetDatabase()
	users := factory.NewTestFactory(db)
	user := func(name string, active bool) int {
		t.Helper()
		id, err := users.CreateUser(&factory.CreateUserOpts{
			FirstName: name, LastName: "User", Email: name + "@example.test", IsActive: active,
		})
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	primary, cover, backup := user("Primary", true), user("Cover", true), user("Backup", true)
	outsider, disabled := user("Outsider", true), user("Disabled", false)
	teams := repository.NewTeamRepository(db)
	teamID, err := teams.Create("Pager", "", "", "", "", primary)
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []int{primary, cover, disabled} {
		if err := teams.AddDirectMember(teamID, id, "member", primary); err != nil {
			t.Fatal(err)
		}
	}
	midnight := time.Date(2026, 7, 17, 22, 0, 0, 0, time.UTC)
	groups := repository.NewGroupRepository(db)
	group, err := groups.Create("Relief", "", &primary, midnight)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := groups.AddMember(int(group), backup, &primary, midnight); err != nil {
		t.Fatal(err)
	}
	if err := teams.AddGroupMapping(teamID, int(group), primary); err != nil {
		t.Fatal(err)
	}
	leave := repository.NewLeaveRepository(db)
	day := "2026-07-18"
	period, err := leave.Create(primary, &backup, day, day, "")
	if err != nil {
		t.Fatal(err)
	}
	service := services.NewOnCallService(db, repository.NewOnCallRepository(db), leave)
	layer := func(name string, priority, id int) models.OnCallScheduleLayer {
		return models.OnCallScheduleLayer{
			Name: name, Priority: priority, RotationType: "daily", HandoffTime: "09:00", StartDate: "2026-07-01",
			Members: []models.OnCallScheduleLayerMember{{UserID: id, UserName: "Scheduled", UserEmail: "scheduled@example.test"}},
		}
	}
	schedule := models.OnCallSchedule{
		ID: 42, TeamID: teamID, Timezone: "Europe/Zurich",
		Layers: []models.OnCallScheduleLayer{layer("Primary", 1, primary)},
	}
	check := func(at time.Time, want ...models.OnCallUserEntry) {
		t.Helper()
		got, err := service.CurrentOnCallForSchedule(&schedule, at)
		if err != nil {
			t.Fatal(err)
		}
		if got.OnCall == nil || !slices.Equal(got.OnCall, want) {
			t.Errorf("at %v got %+v, want %+v", at, got.OnCall, want)
		}
	}
	original := models.OnCallUserEntry{UserID: primary, UserName: "Scheduled", UserEmail: "scheduled@example.test", LayerName: "Primary"}
	replacement := models.OnCallUserEntry{UserID: backup, UserName: "Backup User", UserEmail: "Backup@example.test", LayerName: "Primary"}
	check(midnight.Add(-time.Second), original)
	check(midnight, replacement)
	check(midnight.Add(24*time.Hour-time.Second), replacement)
	check(midnight.Add(24*time.Hour), original)

	schedules := []models.OnCallSchedule{schedule, schedule}
	schedules[1].ID, schedules[1].Timezone = 43, "UTC"
	if err := service.PopulateCurrentOnCall(schedules, midnight); err != nil {
		t.Fatal(err)
	}
	for i, want := range []models.OnCallUserEntry{replacement, original} {
		got := schedules[i].CurrentOnCall
		if got == nil || got.ScheduleID != schedules[i].ID || len(got.OnCall) != 1 || got.OnCall[0] != want {
			t.Errorf("%s roster = %+v, want %+v", schedules[i].Timezone, got, want)
		}
	}

	for _, invalid := range []*int{nil, &outsider, &disabled} {
		if err := leave.Update(period, invalid, day, day, ""); err != nil {
			t.Fatal(err)
		}
		check(midnight)
	}

	schedule.Overrides = []models.OnCallScheduleOverride{{
		UserID: primary, OverrideUserID: cover, OverrideUserName: "Cover User",
		StartTime: midnight.Add(-time.Hour), EndTime: midnight.Add(time.Hour),
	}}
	check(midnight, models.OnCallUserEntry{UserID: cover, UserName: "Cover User", IsOverride: true})
	if _, err := leave.Create(cover, &backup, day, day, ""); err != nil {
		t.Fatal(err)
	}
	schedule.Layers = append(schedule.Layers, layer("Secondary", 2, backup))
	replacement.LayerName, replacement.IsOverride = "", true
	check(midnight, replacement)
	if _, err := leave.Create(backup, &cover, day, day, ""); err != nil {
		t.Fatal(err)
	}
	check(midnight)
}
