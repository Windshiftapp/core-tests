//go:build test

package services_test

import (
	"errors"
	"testing"

	"windshift/internal/repository"
	"windshift/internal/services"
	"windshift/internal/testutils"
	"windshift/internal/testutils/factory"
)

func weekStartPreferencesService(t *testing.T) (*services.UserPreferencesService, int, int) {
	t.Helper()
	db := testutils.CreateTestDB(t, true)
	t.Cleanup(func() { db.Close() })
	f := factory.NewTestFactory(db.GetDatabase())
	first, err := f.CreateUser(nil)
	if err != nil {
		t.Fatal(err)
	}
	second, err := f.CreateUser(nil)
	if err != nil {
		t.Fatal(err)
	}
	return services.NewUserPreferencesService(repository.NewUserPreferencesRepository(db.GetDatabase()), repository.NewThemeRepository(db.GetDatabase())), first, second
}

func TestWeekStartPreferences(t *testing.T) {
	svc, userID, otherID := weekStartPreferencesService(t)
	fresh, err := svc.GetSnapshot(userID)
	if err != nil || fresh.WeekStart != "auto" {
		t.Fatalf("fresh week start = %q, err = %v", fresh.WeekStart, err)
	}
	for _, day := range []string{"sunday", "monday", "tuesday", "wednesday", "thursday", "friday", "saturday", "auto"} {
		t.Run(day, func(t *testing.T) {
			updated, err := svc.UpdateSnapshot(userID, services.UserPreferencesPatch{WeekStartSet: true, WeekStart: day})
			if err != nil || updated.WeekStart != day {
				t.Fatalf("updated week start = %q, err = %v", updated.WeekStart, err)
			}
			_, err = svc.UpdateSnapshot(userID, services.UserPreferencesPatch{CalendarSet: true, Calendar: "persian"})
			if err != nil {
				t.Fatal(err)
			}
			reloaded, err := svc.GetSnapshot(userID)
			if err != nil || reloaded.WeekStart != day || reloaded.Calendar != "persian" {
				t.Fatalf("reloaded = %+v, err = %v", reloaded, err)
			}
			other, err := svc.GetSnapshot(otherID)
			if err != nil || other.WeekStart != "auto" || other.Calendar != "auto" {
				t.Fatalf("other user's preferences changed: %+v, err = %v", other, err)
			}
		})
	}
}

func TestWeekStartPreferencesRejectInvalidWithoutMutation(t *testing.T) {
	svc, userID, _ := weekStartPreferencesService(t)
	for _, day := range []string{"", "Monday", "0", "weekend"} {
		t.Run(day, func(t *testing.T) {
			_, err := svc.UpdateSnapshot(userID, services.UserPreferencesPatch{WeekStartSet: true, WeekStart: day, CalendarSet: true, Calendar: "persian"})
			if !errors.Is(err, services.ErrInvalidWeekStart) {
				t.Fatalf("err = %v", err)
			}
			snapshot, err := svc.GetSnapshot(userID)
			if err != nil || snapshot.WeekStart != "auto" || snapshot.Calendar != "auto" {
				t.Fatalf("invalid patch mutated preferences: %+v, err = %v", snapshot, err)
			}
		})
	}
}
