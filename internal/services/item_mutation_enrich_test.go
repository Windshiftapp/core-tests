//go:build test

package services

import (
	"testing"

	"windshift/internal/testutils"
)

// TestCreateLoadsMilestonesOnce guards the create response path: the joined
// post-commit read already attaches milestones, so enrichment must not repeat
// that lookup (WI-2385).
func TestCreateLoadsMilestonesOnce(t *testing.T) {
	tdb := testutils.CreateTestDB(t, true)
	t.Cleanup(func() { tdb.Close() })
	data := tdb.SeedTestData(t)

	base := tdb.GetDatabase()
	permissions, err := NewPermissionService(base, DefaultPermissionCacheConfig())
	if err != nil {
		t.Fatalf("permission service: %v", err)
	}
	t.Cleanup(func() { _ = permissions.Close() })

	counting := testutils.CountQueriesWithTransactions(base)
	application := NewItemApplicationService(counting, permissions,
		NewItemCreationService(counting, permissions),
		NewItemUpdateApplicationService(counting, permissions),
		NewItemDeletionApplicationService(counting, permissions),
	)
	counting.ResetQueries()
	item, err := application.Create(t.Context(), AuditActor{UserID: data.UserID, Username: "testuser"}, ItemCreateInput{
		WorkspaceID: data.WorkspaceID,
		Title:       "WI-2385 create milestone guard",
		Description: "created",
	})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if got := counting.CountQueriesContaining("FROM item_milestones im"); got != 1 {
		t.Fatalf("milestone hydration = %d, want 1\nqueries:\n%s", got, queryTexts(counting))
	}
	if len(item.Milestones) != 0 {
		t.Fatalf("milestones = %v, want none on a new item", item.Milestones)
	}
	if got := counting.CountQueriesContaining("SELECT DISTINCT p.id FROM time_projects p"); got != 0 {
		t.Fatalf("project masking = %d, want 0 for an item without projects\nqueries:\n%s", got, queryTexts(counting))
	}
	// Create-path reads issued through the mutation services. The permission
	// service is built on the unwrapped base, so its reads are excluded; this is
	// a delta guard, not a cold-request SQL budget.
	if got := int(counting.Queries()); got > 21 {
		t.Fatalf("create-path reads = %d, want <= 21\nqueries:\n%s", got, queryTexts(counting))
	}
}

// TestTransitionLoadsMilestonesOnce guards the HTTP transition path: a real
// transition returns the joined item with milestones, so the response
// enrichment must not load them a second time (WI-2385).
func TestTransitionLoadsMilestonesOnce(t *testing.T) {
	env := newTransitionQueryEnv(t)

	var adminRoleID int
	if err := env.db.QueryRow(`SELECT id FROM workspace_roles WHERE name = 'Administrator'`).Scan(&adminRoleID); err != nil {
		t.Fatalf("load Administrator role: %v", err)
	}
	if _, err := env.db.Exec(`
		INSERT INTO user_workspace_roles (user_id, workspace_id, role_id, granted_at)
		VALUES (?, ?, ?, CURRENT_TIMESTAMP)
	`, env.userID, env.workspaceID, adminRoleID); err != nil {
		t.Fatalf("grant workspace role: %v", err)
	}

	counting := testutils.CountQueriesWithTransactions(env.db)
	permissions, err := NewPermissionService(counting, DefaultPermissionCacheConfig())
	if err != nil {
		t.Fatalf("permission service: %v", err)
	}
	t.Cleanup(func() { _ = permissions.Close() })
	application := NewItemApplicationService(counting, permissions,
		NewItemCreationService(counting, permissions),
		NewItemUpdateApplicationService(counting, permissions),
		NewItemDeletionApplicationService(counting, permissions),
	)

	milestoneID := testutils.InsertID(t, env.db, `
		INSERT INTO milestones (name, status, is_global, workspace_id)
		VALUES ('WI-2385 transition milestone', 'planning', false, ?)
	`, env.workspaceID)
	if _, err := env.db.Exec(`INSERT INTO item_milestones (item_id, milestone_id) VALUES (?, ?)`, env.itemID, milestoneID); err != nil {
		t.Fatalf("attach milestone: %v", err)
	}

	countMilestoneRead := func(state string) {
		t.Helper()
		if got := counting.CountQueriesContaining("FROM item_milestones im"); got != 1 {
			t.Fatalf("%s milestone hydration = %d, want 1\nqueries:\n%s", state, got, queryTexts(counting))
		}
	}
	assertMilestone := func(state string, result *ItemTransitionResult) {
		t.Helper()
		for _, milestone := range result.Item.Milestones {
			if milestone.ID == milestoneID {
				return
			}
		}
		t.Fatalf("%s milestones = %+v, want id %d", state, result.Item.Milestones, milestoneID)
	}

	counting.ResetQueries()
	result, err := application.Transition(t.Context(), AuditActor{UserID: env.userID, Username: "wi-2385"}, env.itemID, env.statusOpenID, nil)
	if err != nil {
		t.Fatalf("transition: %v", err)
	}
	if result.NewStatusID == nil || *result.NewStatusID != env.statusOpenID {
		t.Fatalf("new status = %v, want %d", result.NewStatusID, env.statusOpenID)
	}
	countMilestoneRead("real transition")
	assertMilestone("real transition", result)
	if got := counting.CountQueriesContaining("FROM item_labels il"); got != 1 {
		t.Fatalf("label hydration = %d, want 1\nqueries:\n%s", got, queryTexts(counting))
	}
	if got := counting.CountQueriesContaining("SELECT DISTINCT p.id FROM time_projects p"); got != 0 {
		t.Fatalf("project masking = %d, want 0 for an item without projects\nqueries:\n%s", got, queryTexts(counting))
	}

	// Same-status transition returns the base row and must hydrate milestones on
	// that path, with the attached milestone still present.
	counting.ResetQueries()
	noop, err := application.Transition(t.Context(), AuditActor{UserID: env.userID, Username: "wi-2385"}, env.itemID, env.statusOpenID, nil)
	if err != nil {
		t.Fatalf("same-status transition: %v", err)
	}
	if !noop.NoOp {
		t.Fatalf("same-status transition NoOp = false, want true")
	}
	countMilestoneRead("same-status transition")
	assertMilestone("same-status transition", noop)
}
