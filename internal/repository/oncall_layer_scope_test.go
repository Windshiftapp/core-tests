//go:build test

package repository

import (
	"errors"
	"testing"

	"windshift/internal/database"
	"windshift/internal/testutils"
)

func TestOnCallLayerMutationsRequireMatchingSchedule(t *testing.T) {
	t.Parallel()
	tdb := testutils.CreateTestDB(t, true)
	t.Cleanup(func() { _ = tdb.Close() })
	db := tdb.GetDatabase()
	repo := NewOnCallRepository(db)
	userID := testutils.InsertID(t, db, `INSERT INTO users (email, username, first_name, last_name)
		VALUES ('owner@example.test', 'owner', 'Layer', 'Owner')`)
	otherID := testutils.InsertID(t, db, `INSERT INTO users (email, username, first_name, last_name)
		VALUES ('other@example.test', 'other', 'Other', 'User')`)
	teamID, err := NewTeamRepository(db).Create("Support", "", "", "", "", userID)
	if err != nil {
		t.Fatal(err)
	}
	otherSchedule, err := repo.CreateSchedule(teamID, "Secondary", "", "UTC", userID)
	if err != nil {
		t.Fatal(err)
	}
	scheduleID, err := repo.CreateSchedule(teamID, "Primary", "", "UTC", userID)
	if err != nil {
		t.Fatal(err)
	}

	notFound := func(err error) bool { return errors.Is(err, ErrNotFound) }
	for _, tc := range []struct {
		name    string
		mutate  func(int) error
		wantErr func(error) bool
	}{
		{"update", func(id int) error {
			return repo.UpdateLayer(otherSchedule, id, "Changed", 2, "daily", 1, "09:00", "2026-01-01", nil)
		}, notFound},
		{"delete", func(id int) error {
			return repo.DeleteLayer(otherSchedule, id)
		}, notFound},
		{"replace members", func(id int) error {
			return repo.SetLayerMembers(otherSchedule, id, []int{otherID})
		}, notFound},
		{"clear members", func(id int) error {
			return repo.SetLayerMembers(otherSchedule, id, nil)
		}, notFound},
		{"rollback duplicate member", func(id int) error {
			return repo.SetLayerMembers(scheduleID, id, []int{otherID, otherID})
		}, database.IsUniqueConstraintError},
	} {
		t.Run(tc.name, func(t *testing.T) {
			id, err := repo.AddLayer(scheduleID, "Original", 1, "daily", 1, "00:00", "2026-01-01", nil)
			if err != nil {
				t.Fatal(err)
			}
			if err := repo.SetLayerMembers(scheduleID, id, []int{userID}); err != nil {
				t.Fatal(err)
			}
			if err := tc.mutate(id); !tc.wantErr(err) {
				t.Errorf("unexpected mutation error: %v", err)
			}
			layer, err := repo.GetLayerByID(id)
			if err != nil || layer.Name != "Original" || layer.ScheduleID != scheduleID {
				t.Fatalf("layer after rejected mutation = %+v, err = %v", layer, err)
			}
			members, err := repo.GetLayerMembers(id)
			if err != nil || len(members) != 1 || members[0].UserID != userID {
				t.Fatalf("members after rejected mutation = %+v, err = %v", members, err)
			}
		})
	}
}
