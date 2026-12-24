//go:build test

package services

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"windshift/internal/models"
	"windshift/internal/testutils"
)

// rosterFixture is the shared setup for the bounded-roster tests: three
// workspaces whose grant shapes exercise every way a user can be on a roster.
type rosterFixture struct {
	openWorkspaceID       int
	restrictedWorkspaceID int
	personalWorkspaceID   int
	userIDs               []int
	byName                map[string]int
}

func seedRosterFixture(t *testing.T) (rosterFixture, *testutils.TestDB) {
	t.Helper()
	tdb := testutils.CreateTestDB(t, true)
	db := tdb.GetDatabase()

	insertWorkspace := func(name, key string, personal bool, ownerID *int) int {
		t.Helper()
		return testutils.InsertID(t, db, `
			INSERT INTO workspaces (name, key, active, is_personal, owner_id)
			VALUES (?, ?, true, ?, ?)
		`, name, key, personal, ownerID)
	}
	openWorkspaceID := insertWorkspace("Roster open", "ROSTO", false, nil)
	restrictedWorkspaceID := insertWorkspace("Roster restricted", "ROSTR", false, nil)

	insertUser := func(username string, active, agent bool, ownerID *int) int {
		t.Helper()
		return testutils.InsertID(t, db, `
			INSERT INTO users (email, username, first_name, last_name, is_active, is_agent, agent_owner_user_id)
			VALUES (?, ?, ?, 'User', ?, ?, ?)
		`, username+"@example.com", username, username, active, agent, ownerID)
	}
	// The test database seeds one reference user (id 1) that audit FKs point at;
	// it has no grants, so it belongs to open-workspace rosters.
	var seededID int
	if err := db.QueryRow(`SELECT id FROM users WHERE username = 'testuser'`).Scan(&seededID); err != nil {
		t.Fatalf("load seeded user: %v", err)
	}
	byName := map[string]int{"testuser": seededID}
	directID := insertUser("direct", true, false, nil)
	byName["direct"] = directID
	personalWorkspaceID := insertWorkspace("Personal roster", "ROSTP", true, &directID)

	groupID := testutils.InsertID(t, db, `INSERT INTO groups (name, is_active) VALUES ('Roster group', true)`)
	insertGroupMember := func(userID int) {
		t.Helper()
		if _, err := db.Exec(`INSERT INTO group_members (group_id, user_id) VALUES (?, ?)`, groupID, userID); err != nil {
			t.Fatalf("add group member: %v", err)
		}
	}

	groupUserID := insertUser("grouped", true, false, nil)
	byName["grouped"] = groupUserID
	insertGroupMember(groupUserID)
	plainUserID := insertUser("plain", true, false, nil)
	byName["plain"] = plainUserID
	adminID := insertUser("admin", true, false, nil)
	byName["admin"] = adminID
	bareAdminID := insertUser("bare-admin", true, false, nil)
	byName["bare-admin"] = bareAdminID
	inactiveID := insertUser("inactive", false, false, nil)
	byName["inactive"] = inactiveID
	readyAgentID := insertUser("ready-agent", true, true, nil)
	byName["ready-agent"] = readyAgentID
	inheritedAgentID := insertUser("inherited-agent", true, true, &directID)
	byName["inherited-agent"] = inheritedAgentID
	adminOwnedAgentID := insertUser("admin-owned-agent", true, true, &bareAdminID)
	byName["admin-owned-agent"] = adminOwnedAgentID
	unboundAgentID := insertUser("unbound-agent", true, true, nil)
	byName["unbound-agent"] = unboundAgentID
	labelOnlyUserID := insertUser("label-only", true, false, nil)
	byName["label-only"] = labelOnlyUserID
	inactiveGroupUserID := insertUser("inactive-group", true, false, nil)
	byName["inactive-group"] = inactiveGroupUserID

	if _, err := db.Exec(`
		INSERT INTO user_global_permissions (user_id, permission_id)
		SELECT id, (SELECT id FROM permissions WHERE permission_key = 'system.admin')
		FROM users WHERE id IN (?, ?)
	`, adminID, bareAdminID); err != nil {
		t.Fatalf("grant system admin: %v", err)
	}

	roleID := func(name string) int {
		t.Helper()
		var id int
		if err := db.QueryRow(`SELECT id FROM workspace_roles WHERE name = ?`, name).Scan(&id); err != nil {
			t.Fatalf("load %s role: %v", name, err)
		}
		return id
	}
	grantRole := func(userID, workspaceID, roleID int) {
		t.Helper()
		if _, err := db.Exec(`
			INSERT INTO user_workspace_roles (user_id, workspace_id, role_id) VALUES (?, ?, ?)
		`, userID, workspaceID, roleID); err != nil {
			t.Fatalf("grant role %d to user %d in workspace %d: %v", roleID, userID, workspaceID, err)
		}
	}
	// Explicit Viewer assignments close the Everyone fallback for this
	// workspace, so only grant holders belong on its roster.
	grantRole(directID, restrictedWorkspaceID, roleID("Viewer"))
	grantRole(readyAgentID, restrictedWorkspaceID, roleID("Viewer"))
	grantRole(unboundAgentID, restrictedWorkspaceID, roleID("Viewer"))
	grantRole(inactiveID, restrictedWorkspaceID, roleID("Viewer"))
	grantRole(adminID, restrictedWorkspaceID, roleID("Editor"))
	if _, err := db.Exec(`
		INSERT INTO group_workspace_roles (group_id, workspace_id, role_id) VALUES (?, ?, ?)
	`, groupID, restrictedWorkspaceID, roleID("Viewer")); err != nil {
		t.Fatalf("grant group Viewer role: %v", err)
	}

	// Label-only custom roles are ignored by the permission cache, and inactive
	// groups grant nothing, so neither path may add these users.
	labelOnlyRoleID := testutils.InsertID(t, db, `
		INSERT INTO workspace_roles (name, permissions_enabled) VALUES ('Label only', false)
	`)
	if _, err := db.Exec(`
		INSERT INTO role_permissions (role_id, permission_id)
		VALUES (?, (SELECT id FROM permissions WHERE permission_key = 'item.view'))
	`, labelOnlyRoleID); err != nil {
		t.Fatalf("map label-only role permission: %v", err)
	}
	grantRole(labelOnlyUserID, restrictedWorkspaceID, labelOnlyRoleID)
	inactiveGroupID := testutils.InsertID(t, db, `INSERT INTO groups (name, is_active) VALUES ('Roster inactive group', false)`)
	if _, err := db.Exec(`INSERT INTO group_members (group_id, user_id) VALUES (?, ?)`, inactiveGroupID, inactiveGroupUserID); err != nil {
		t.Fatalf("add inactive group member: %v", err)
	}
	if _, err := db.Exec(`
		INSERT INTO group_workspace_roles (group_id, workspace_id, role_id) VALUES (?, ?, ?)
	`, inactiveGroupID, restrictedWorkspaceID, roleID("Viewer")); err != nil {
		t.Fatalf("grant inactive group Viewer role: %v", err)
	}

	insertBinding := func(userID int) {
		t.Helper()
		if _, err := db.Exec(`
			INSERT INTO workspace_agent_bindings
				(workspace_id, acting_user_id, acting_user_kind, lifecycle, created_by_user_id)
			VALUES (?, ?, 'agent', ?, ?)
		`, restrictedWorkspaceID, userID, models.AgentLifecycleReady, directID); err != nil {
			t.Fatalf("bind agent %d: %v", userID, err)
		}
	}
	insertBinding(readyAgentID)
	insertBinding(inheritedAgentID)
	insertBinding(adminOwnedAgentID)

	return rosterFixture{
		openWorkspaceID:       openWorkspaceID,
		restrictedWorkspaceID: restrictedWorkspaceID,
		personalWorkspaceID:   personalWorkspaceID,
		userIDs: []int{
			seededID, directID, groupUserID, plainUserID, adminID, bareAdminID, inactiveID,
			readyAgentID, inheritedAgentID, adminOwnedAgentID, unboundAgentID,
			labelOnlyUserID, inactiveGroupUserID,
		},
		byName: byName,
	}, tdb
}

func rosterUserIDs(users []models.User) map[int]bool {
	ids := make(map[int]bool, len(users))
	for _, user := range users {
		ids[user.ID] = true
	}
	return ids
}

// The bounded roster query must list exactly the users CanAct admits. CanAct
// keeps the permission-snapshot path, so comparing the two pins the SQL grant
// joins to the snapshot builder's grant sources.
func TestWorkspaceUserResolverRosterMatchesCanAct(t *testing.T) {
	fixture, tdb := seedRosterFixture(t)
	t.Cleanup(func() { _ = tdb.Close() })
	db := tdb.GetDatabase()

	config := DefaultPermissionCacheConfig()
	config.WarmupOnStartup = false
	config.PreWarmActive = false
	permissions, err := NewPermissionService(db, config)
	if err != nil {
		t.Fatalf("permission service: %v", err)
	}
	t.Cleanup(func() { _ = permissions.Close() })
	resolver := NewWorkspaceUserResolver(db, permissions)

	expected := map[int][]string{
		fixture.openWorkspaceID:       {"testuser", "direct", "grouped", "plain", "admin", "bare-admin", "label-only", "inactive-group"},
		fixture.restrictedWorkspaceID: {"direct", "grouped", "admin", "ready-agent", "inherited-agent"},
		fixture.personalWorkspaceID:   {"direct"},
	}
	for workspaceID, names := range expected {
		t.Run(fmt.Sprintf("workspace_%d", workspaceID), func(t *testing.T) {
			users, err := resolver.List(context.Background(), workspaceID)
			if err != nil {
				t.Fatalf("List: %v", err)
			}
			got := rosterUserIDs(users)
			want := make(map[int]bool, len(names))
			for _, name := range names {
				want[fixture.byName[name]] = true
			}
			for id := range want {
				if !got[id] {
					t.Errorf("%s (id %d) missing from roster %v", rosterName(fixture, id), id, rosterKeys(got))
				}
			}
			for id := range got {
				if want[id] {
					continue
				}
				t.Errorf("%s (id %d) listed but not expected: %v", rosterName(fixture, id), id, names)
			}

			// List and CanAct are one contract; check every user in both
			// directions, not just the fixture's expectations.
			for _, userID := range fixture.userIDs {
				canAct, err := resolver.CanAct(context.Background(), userID, workspaceID)
				if err != nil {
					t.Fatalf("CanAct user %d: %v", userID, err)
				}
				if canAct != got[userID] {
					t.Errorf("user %d (%s): List membership %v, CanAct %v",
						userID, rosterName(fixture, userID), got[userID], canAct)
				}
			}
		})
	}

	t.Run("roster fields stay picker-shaped", func(t *testing.T) {
		users, err := resolver.List(context.Background(), fixture.restrictedWorkspaceID)
		if err != nil {
			t.Fatalf("List: %v", err)
		}
		for _, user := range users {
			if user.Email != "" || user.Timezone != "" || user.Language != "" {
				t.Errorf("roster leaked private fields for user %d: %+v", user.ID, user)
			}
			if user.FullName == "" {
				t.Errorf("roster returned an empty full name for user %d", user.ID)
			}
		}
	})
}

func rosterName(fixture rosterFixture, id int) string {
	for name, candidate := range fixture.byName {
		if candidate == id {
			return name
		}
	}
	return "unknown"
}

func rosterKeys(ids map[int]bool) []int {
	out := make([]int, 0, len(ids))
	for id := range ids {
		out = append(out, id)
	}
	return out
}

// The restricted roster must come from the workspace grant tables: no
// directory read, no permission snapshot for unrelated accounts, and the query
// count must not grow with the instance user population.
func TestWorkspaceUserResolverRestrictedRosterBoundsCost(t *testing.T) {
	tdb := testutils.CreateTestDB(t, true)
	t.Cleanup(func() { _ = tdb.Close() })
	db := tdb.GetDatabase()

	insertWorkspace := func(name, key string) int {
		t.Helper()
		return testutils.InsertID(t, db, `
			INSERT INTO workspaces (name, key, active) VALUES (?, ?, true)
		`, name, key)
	}
	restrictedWorkspaceID := insertWorkspace("Bounded restricted", "BNDR")
	openWorkspaceID := insertWorkspace("Bounded open", "BNDO")

	insertUser := func(username string) int {
		t.Helper()
		return testutils.InsertID(t, db, `
			INSERT INTO users (email, username, first_name, last_name, is_active)
			VALUES (?, ?, ?, 'User', true)
		`, username+"@example.com", username, username)
	}
	grantViewer := func(userID, workspaceID int) {
		t.Helper()
		if _, err := db.Exec(`
			INSERT INTO user_workspace_roles (user_id, workspace_id, role_id)
			VALUES (?, ?, (SELECT id FROM workspace_roles WHERE name = 'Viewer'))
		`, userID, workspaceID); err != nil {
			t.Fatalf("grant Viewer: %v", err)
		}
	}
	memberOne := insertUser("bounded-one")
	memberTwo := insertUser("bounded-two")
	grantViewer(memberOne, restrictedWorkspaceID)
	grantViewer(memberTwo, restrictedWorkspaceID)

	counting := testutils.CountQueries(db)
	config := DefaultPermissionCacheConfig()
	config.WarmupOnStartup = false
	config.PreWarmActive = false
	permissions, err := NewPermissionService(counting, config)
	if err != nil {
		t.Fatalf("permission service: %v", err)
	}
	t.Cleanup(func() { _ = permissions.Close() })
	resolver := NewWorkspaceUserResolver(counting, permissions)

	type measurement struct {
		rosterSize int
		queries    int
		texts      []string
		snapshots  int64
	}
	measure := func(workspaceID int) measurement {
		t.Helper()
		before := permissions.GetCacheStats().TotalUsers
		counting.ResetQueries()
		users, err := resolver.List(context.Background(), workspaceID)
		if err != nil {
			t.Fatalf("List: %v", err)
		}
		after := permissions.GetCacheStats().TotalUsers
		return measurement{
			rosterSize: len(users),
			queries:    len(counting.QueryTexts()),
			texts:      counting.QueryTexts(),
			snapshots:  after - before,
		}
	}

	// Cold: the Everyone fallback table has not been built yet.
	cold := measure(restrictedWorkspaceID)
	if cold.rosterSize != 2 {
		t.Fatalf("cold restricted roster size = %d, want 2", cold.rosterSize)
	}
	if cold.snapshots != 0 {
		t.Fatalf("cold restricted roster built %d permission snapshots, want 0", cold.snapshots)
	}

	// Warm: repeat with unchanged membership.
	warm := measure(restrictedWorkspaceID)
	if warm.queries > cold.queries {
		t.Fatalf("warm roster issued %d queries, more than cold %d", warm.queries, cold.queries)
	}
	if warm.snapshots != 0 {
		t.Fatalf("warm restricted roster built %d permission snapshots, want 0", warm.snapshots)
	}

	// Grow the unrelated population; the roster work must not change.
	for index := 0; index < 40; index++ {
		insertUser(fmt.Sprintf("unrelated-%02d", index))
	}
	grown := measure(restrictedWorkspaceID)
	if grown.rosterSize != 2 {
		t.Fatalf("grown restricted roster size = %d, want 2", grown.rosterSize)
	}
	if grown.queries != warm.queries {
		t.Fatalf("restricted roster issued %d queries for 2 members and 40 extra users, %d before: the directory scan is back",
			grown.queries, warm.queries)
	}
	if grown.snapshots != 0 {
		t.Fatalf("restricted roster built %d permission snapshots with extra users, want 0", grown.snapshots)
	}
	for _, text := range grown.texts {
		if strings.Contains(text, "ORDER BY first_name, last_name") {
			t.Fatalf("restricted roster loaded the instance directory: %s", text)
		}
	}
	foundGrantQuery := false
	for _, text := range grown.texts {
		if strings.Contains(text, "WITH granted") {
			foundGrantQuery = true
			break
		}
	}
	if !foundGrantQuery {
		t.Fatalf("restricted roster did not use the grant query: %v", grown.texts)
	}

	// The open workspace has to read the directory, but still pays no
	// per-user permission snapshot and stays constant as users are added.
	openWarm := measure(openWorkspaceID)
	if openWarm.snapshots != 0 {
		t.Fatalf("open roster built %d permission snapshots, want 0", openWarm.snapshots)
	}
	for index := 0; index < 40; index++ {
		insertUser(fmt.Sprintf("unrelated-open-%02d", index))
	}
	openGrown := measure(openWorkspaceID)
	if openGrown.snapshots != 0 {
		t.Fatalf("open roster built %d permission snapshots after growth, want 0", openGrown.snapshots)
	}
	if openGrown.queries != openWarm.queries {
		t.Fatalf("open roster issued %d queries after growth, %d before", openGrown.queries, openWarm.queries)
	}
	if openGrown.rosterSize != openWarm.rosterSize+40 {
		t.Fatalf("open roster size = %d after adding 40 users to a %d roster", openGrown.rosterSize, openWarm.rosterSize)
	}

	t.Logf("query counts (engine=%s): restricted cold=%d warm=%d grown=%d; open warm=%d grown=%d",
		tdb.Engine, cold.queries, warm.queries, grown.queries, openWarm.queries, openGrown.queries)
}

// With the strict switch on, the roster is the explicit Editor and
// Administrator membership of the workspace, even in an open workspace. Viewer
// holders, unaffiliated users, and bare admins drop out; owned agents follow
// their owner.
func TestWorkspaceUserResolverRestrictAssigneesToMembers(t *testing.T) {
	tdb := testutils.CreateTestDB(t, true)
	t.Cleanup(func() { _ = tdb.Close() })
	db := tdb.GetDatabase()

	workspaceID := testutils.InsertID(t, db, `
		INSERT INTO workspaces (name, key, active, restrict_assignees_to_members)
		VALUES ('Members only', 'MMBO', true, true)
	`)
	insertUser := func(username string, agent bool, ownerID *int) int {
		t.Helper()
		return testutils.InsertID(t, db, `
			INSERT INTO users (email, username, first_name, last_name, is_active, is_agent, agent_owner_user_id)
			VALUES (?, ?, ?, 'User', true, ?, ?)
		`, username+"@example.com", username, username, agent, ownerID)
	}
	editorID := insertUser("editor", false, nil)
	administratorID := insertUser("administrator", false, nil)
	groupEditorID := insertUser("group-editor", false, nil)
	viewerID := insertUser("viewer", false, nil)
	plainID := insertUser("plain", false, nil)
	bareAdminID := insertUser("bare-admin", false, nil)
	editorAgentID := insertUser("editor-agent", true, &editorID)
	viewerAgentID := insertUser("viewer-agent", true, &viewerID)
	unboundEditorAgentID := insertUser("unbound-editor-agent", true, nil)

	if _, err := db.Exec(`
		INSERT INTO user_global_permissions (user_id, permission_id)
		VALUES (?, (SELECT id FROM permissions WHERE permission_key = 'system.admin'))
	`, bareAdminID); err != nil {
		t.Fatalf("grant system admin: %v", err)
	}

	roleID := func(name string) int {
		t.Helper()
		var id int
		if err := db.QueryRow(`SELECT id FROM workspace_roles WHERE name = ?`, name).Scan(&id); err != nil {
			t.Fatalf("load %s role: %v", name, err)
		}
		return id
	}
	grantRole := func(userID, roleID int) {
		t.Helper()
		if _, err := db.Exec(`
			INSERT INTO user_workspace_roles (user_id, workspace_id, role_id) VALUES (?, ?, ?)
		`, userID, workspaceID, roleID); err != nil {
			t.Fatalf("grant role %d to user %d: %v", roleID, userID, err)
		}
	}
	grantRole(editorID, roleID("Editor"))
	grantRole(administratorID, roleID("Administrator"))
	grantRole(viewerID, roleID("Viewer"))
	grantRole(unboundEditorAgentID, roleID("Editor"))

	groupID := testutils.InsertID(t, db, `INSERT INTO groups (name, is_active) VALUES ('Editors', true)`)
	if _, err := db.Exec(`INSERT INTO group_members (group_id, user_id) VALUES (?, ?)`, groupID, groupEditorID); err != nil {
		t.Fatalf("add group editor: %v", err)
	}
	if _, err := db.Exec(`
		INSERT INTO group_workspace_roles (group_id, workspace_id, role_id) VALUES (?, ?, ?)
	`, groupID, workspaceID, roleID("Editor")); err != nil {
		t.Fatalf("grant group Editor role: %v", err)
	}

	for _, agentID := range []int{editorAgentID, viewerAgentID} {
		if _, err := db.Exec(`
			INSERT INTO workspace_agent_bindings
				(workspace_id, acting_user_id, acting_user_kind, lifecycle, created_by_user_id)
			VALUES (?, ?, 'agent', ?, ?)
		`, workspaceID, agentID, models.AgentLifecycleReady, editorID); err != nil {
			t.Fatalf("bind agent %d: %v", agentID, err)
		}
	}

	// A personal workspace ignores the switch: the owner is the only member and
	// must stay assignable to their own items.
	personalWorkspaceID := testutils.InsertID(t, db, `
		INSERT INTO workspaces (name, key, active, is_personal, owner_id, restrict_assignees_to_members)
		VALUES ('Personal members only', 'PMBO', true, true, ?, true)
	`, plainID)

	config := DefaultPermissionCacheConfig()
	config.WarmupOnStartup = false
	config.PreWarmActive = false
	permissions, err := NewPermissionService(db, config)
	if err != nil {
		t.Fatalf("permission service: %v", err)
	}
	t.Cleanup(func() { _ = permissions.Close() })
	resolver := NewWorkspaceUserResolver(db, permissions)

	users, err := resolver.List(context.Background(), workspaceID)
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	roster := rosterUserIDs(users)
	want := map[int]bool{
		editorID: true, administratorID: true, groupEditorID: true, editorAgentID: true,
	}
	for id := range want {
		if !roster[id] {
			t.Errorf("user %d missing from restricted roster %v", id, rosterKeys(roster))
		}
	}
	excluded := []int{viewerID, plainID, bareAdminID, viewerAgentID, unboundEditorAgentID}
	for _, id := range excluded {
		if roster[id] {
			t.Errorf("user %d listed in a members-only roster", id)
		}
	}

	// CanAct is the write-path contract and must match the roster exactly.
	for _, userID := range append([]int{editorID, administratorID, groupEditorID, viewerID, plainID, bareAdminID, editorAgentID, viewerAgentID, unboundEditorAgentID}) {
		canAct, err := resolver.CanAct(context.Background(), userID, workspaceID)
		if err != nil {
			t.Fatalf("CanAct user %d: %v", userID, err)
		}
		if canAct != roster[userID] {
			t.Errorf("user %d: List membership %v, CanAct %v", userID, roster[userID], canAct)
		}
	}

	personal, err := resolver.List(context.Background(), personalWorkspaceID)
	if err != nil {
		t.Fatalf("List personal: %v", err)
	}
	personalRoster := rosterUserIDs(personal)
	if !personalRoster[plainID] || len(personalRoster) != 1 {
		t.Fatalf("personal workspace roster = %v, want only the owner %d", rosterKeys(personalRoster), plainID)
	}
}
