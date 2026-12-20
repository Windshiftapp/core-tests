//go:build test

package services

import (
	"testing"

	"windshift/internal/database"
	"windshift/internal/testutils"
)

func newMilestoneReleaseTestService(t *testing.T) (*PlanningService, database.Database) {
	t.Helper()
	// Milestone history fixtures supply their own user at ID 1.
	db := testutils.CreateFreshDB(t, false)
	if err := db.Initialize(); err != nil {
		_ = db.Close()
		t.Fatal(err)
	}
	return NewPlanningService(db), db
}

func insertGlobalMilestone(t *testing.T, db database.Database, name string) int {
	t.Helper()
	return testutils.InsertID(t, db, `INSERT INTO milestones(name, description, status, is_global) VALUES (?, '', 'planning', true)`, name)
}
