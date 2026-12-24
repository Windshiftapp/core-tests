//go:build test

package repository_test

import (
	"testing"

	"windshift/internal/repository"
	"windshift/internal/testutils"
)

func TestTeamReadsWithoutDescription(t *testing.T) {
	t.Parallel()
	db := testutils.CreateTestDB(t, true)
	t.Cleanup(func() { _ = db.Close() })
	user := db.SeedTestData(t).UserID
	id := testutils.InsertID(t, db.Database, `INSERT INTO teams (name) VALUES ('Support')`)
	repo := repository.NewTeamRepository(db.Database)
	if err := repo.AddDirectMember(id, user, "member", user); err != nil {
		t.Fatal(err)
	}

	team, err := repo.GetByID(id)
	if err != nil || team == nil || team.Name != "Support" || team.Description != "" {
		t.Errorf("GetByID: team=%+v err=%v", team, err)
	}
	all, err := repo.List()
	if err != nil || len(all) != 1 || all[0].ID != id || all[0].Description != "" {
		t.Errorf("List: teams=%+v err=%v", all, err)
	}
	mine, err := repo.GetTeamsForUser(user)
	if err != nil || len(mine) != 1 || mine[0].ID != id || mine[0].Description != "" {
		t.Errorf("GetTeamsForUser: teams=%+v err=%v", mine, err)
	}
}
