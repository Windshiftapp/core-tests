//go:build test

package services_test

import (
	"fmt"
	"strings"
	"testing"

	"windshift/internal/repository"
	"windshift/internal/services"
	"windshift/internal/testutils"
)

func TestItemHistoryBatchesDirectReferencesAndPreservesOrder(t *testing.T) {
	t.Parallel()
	tdb := testutils.CreateTestDB(t, true)
	t.Cleanup(func() { _ = tdb.Close() })
	data := tdb.SeedTestData(t)
	db := tdb.GetDatabase()

	for _, row := range []struct {
		username, first, last, email string
	}{
		{"spaced", " Ada ", " Lovelace ", "spaced@example.test"},
		{"blankuser", "", "", "blank@example.test"},
		{"fallback", "", "", "fallback@example.test"},
	} {
		if _, err := db.Exec(`
			INSERT INTO users (email, username, first_name, last_name, is_active)
			VALUES (?, ?, ?, ?, true)
		`, row.email, row.username, row.first, row.last); err != nil {
			t.Fatalf("insert user: %v", err)
		}
	}
	var spacedID, blankID, fallbackID int
	if err := db.QueryRow(`SELECT id FROM users WHERE username = 'spaced'`).Scan(&spacedID); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(`SELECT id FROM users WHERE username = 'blankuser'`).Scan(&blankID); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(`SELECT id FROM users WHERE username = 'fallback'`).Scan(&fallbackID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`UPDATE users SET first_name = '' , last_name = '' WHERE id = ?`, blankID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`UPDATE users SET first_name = '' , last_name = '' WHERE id = ?`, fallbackID); err != nil {
		t.Fatal(err)
	}

	milestoneIDs := make([]int, 0, 20)
	milestoneNames := make(map[int]string, 20)
	for i := 0; i < 20; i++ {
		var id int
		name := fmt.Sprintf("Milestone %02d", i+1)
		if err := db.QueryRowWrite(`INSERT INTO milestones (name, is_global, workspace_id) VALUES (?, false, ?) RETURNING id`, name, data.WorkspaceID).Scan(&id); err != nil {
			t.Fatalf("insert milestone: %v", err)
		}
		milestoneIDs = append(milestoneIDs, id)
		milestoneNames[id] = name
	}

	counting := testutils.CountQueries(db)
	permissions, err := services.NewPermissionService(counting, services.DefaultPermissionCacheConfig())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = permissions.Close() })
	creation := services.NewItemCreationService(counting, permissions)
	update := services.NewItemUpdateApplicationService(counting, permissions)
	deletion := services.NewItemDeletionApplicationService(counting, permissions)
	application := services.NewItemApplicationService(counting, permissions, creation, update, deletion).
		WithAssetPermissions(services.NewAssetPermissionService(repository.NewAssetRepository(counting), permissions))
	resolver := services.NewIDResolverService(counting)

	actor := services.AuditActor{UserID: data.UserID, Username: "testuser"}
	created, err := application.Create(t.Context(), actor, services.ItemCreateInput{
		WorkspaceID: data.WorkspaceID,
		Title:       "History prefetch",
	})
	if err != nil {
		t.Fatalf("create item: %v", err)
	}
	insertItemHistory(t, tdb, created.ID, data.UserID, "assignee_id", "", fmt.Sprintf("%d", spacedID))
	insertItemHistory(t, tdb, created.ID, data.UserID, "assignee_id", fmt.Sprintf("%d", spacedID), fmt.Sprintf("%d", blankID))
	insertItemHistory(t, tdb, created.ID, data.UserID, "creator_id", "2147483648", fmt.Sprintf("%d", fallbackID))
	insertItemHistory(t, tdb, created.ID, data.UserID, "reporter_id", "not-a-number", fmt.Sprintf("%d", spacedID))
	oldMilestones := strings.Join([]string{
		fmt.Sprintf("%d", milestoneIDs[0]),
		fmt.Sprintf(" %d ", milestoneIDs[1]),
		"not-a-number",
		"999999",
		"2147483648",
		fmt.Sprintf("%d", milestoneIDs[0]),
		fmt.Sprintf("%d", milestoneIDs[2]),
	}, ",")
	newMilestones := strings.Join([]string{
		fmt.Sprintf("%d", milestoneIDs[3]),
		fmt.Sprintf("%d", milestoneIDs[4]),
		fmt.Sprintf("%d", milestoneIDs[3]),
	}, ",")
	insertItemHistory(t, tdb, created.ID, data.UserID, "milestones", oldMilestones, newMilestones)
	insertItemHistory(t, tdb, created.ID, data.UserID, "milestone_id", "", fmt.Sprintf("%d", milestoneIDs[5]))

	counting.ResetQueries()
	history, err := application.History(t.Context(), data.UserID, created.ID)
	if err != nil {
		t.Fatalf("load history: %v", err)
	}
	if got := counting.CountQueriesContaining("COALESCE(first_name || ' ' || last_name, username) FROM users WHERE id IN ("); got != 1 {
		t.Fatalf("history user prefetch ran %d times, want 1", got)
	}
	if got := counting.CountQueriesContaining("FROM milestones WHERE id IN ("); got != 1 {
		t.Fatalf("history milestone prefetch ran %d times, want 1", got)
	}
	wantOldMilestones := strings.Join([]string{
		milestoneNames[milestoneIDs[0]],
		milestoneNames[milestoneIDs[1]],
		milestoneNames[milestoneIDs[0]],
		milestoneNames[milestoneIDs[2]],
	}, ", ")
	wantNewMilestones := strings.Join([]string{
		milestoneNames[milestoneIDs[3]],
		milestoneNames[milestoneIDs[4]],
		milestoneNames[milestoneIDs[3]],
	}, ", ")

	type resolved struct {
		field, oldValue, newValue string
	}
	var entries []resolved
	for _, entry := range history {
		value := resolved{field: entry.FieldName}
		if entry.ResolvedOldValue != nil {
			value.oldValue = *entry.ResolvedOldValue
		}
		if entry.ResolvedNewValue != nil {
			value.newValue = *entry.ResolvedNewValue
		}
		entries = append(entries, value)
	}

	spacedName := resolver.ResolveUserName(spacedID)
	blankName := resolver.ResolveUserName(blankID)
	fallbackName := resolver.ResolveUserName(fallbackID)
	if spacedName != " Ada   Lovelace " || blankName != " " || fallbackName != " " {
		t.Fatalf("single resolver names changed: spaced=%q blank=%q fallback=%q", spacedName, blankName, fallbackName)
	}
	var sawAssigneeInitial, sawAssigneeSecond, sawCreator, sawReporter, sawMilestones, sawMilestoneID resolved
	for _, entry := range entries {
		switch entry.field {
		case "assignee_id":
			if entry.newValue == blankName {
				sawAssigneeSecond = entry
			} else if entry.newValue == spacedName {
				sawAssigneeInitial = entry
			}
		case "creator_id":
			if entry.newValue == fallbackName {
				sawCreator = entry
			}
		case "reporter_id":
			if entry.newValue == spacedName {
				sawReporter = entry
			}
		case "milestones":
			sawMilestones = entry
		case "milestone_id":
			sawMilestoneID = entry
		}
	}
	if sawAssigneeInitial.newValue != spacedName {
		t.Fatalf("spaced assignee = %+v, want %q", entries, spacedName)
	}
	if sawAssigneeSecond.oldValue != spacedName || sawAssigneeSecond.newValue != blankName {
		t.Fatalf("blank assignee = %+v, want %q -> %q", sawAssigneeSecond, spacedName, blankName)
	}
	if sawCreator.oldValue != "" || sawCreator.newValue != fallbackName {
		t.Fatalf("creator = %+v, want missing old and %q new", sawCreator, fallbackName)
	}
	if sawReporter.oldValue != "" || sawReporter.newValue != spacedName {
		t.Fatalf("reporter = %+v, want malformed old skipped and %q new", sawReporter, spacedName)
	}
	if sawMilestones.oldValue != wantOldMilestones || sawMilestones.newValue != wantNewMilestones {
		t.Fatalf("milestones = %+v, want %q -> %q", sawMilestones, wantOldMilestones, wantNewMilestones)
	}
	if sawMilestoneID.newValue != milestoneNames[milestoneIDs[5]] {
		t.Fatalf("milestone_id = %+v, want %q", sawMilestoneID, milestoneNames[milestoneIDs[5]])
	}

	exactUsers := resolver.ResolveUserNamesExact([]int{spacedID, 2147483648})
	if exactUsers[spacedID] != spacedName || len(exactUsers) != 1 {
		t.Fatalf("exact users = %v, want only %q for id %d", exactUsers, spacedName, spacedID)
	}
	exactMilestones := resolver.ResolveMilestoneNames([]int{milestoneIDs[0], 2147483648})
	if exactMilestones[milestoneIDs[0]] != milestoneNames[milestoneIDs[0]] || len(exactMilestones) != 1 {
		t.Fatalf("exact milestones = %v, want only %q for id %d", exactMilestones, milestoneNames[milestoneIDs[0]], milestoneIDs[0])
	}
}

func TestIDResolverKeepsSQLiteInt64IDs(t *testing.T) {
	t.Parallel()
	if testutils.IsPostgres() {
		t.Skip("SQLite integer primary keys support 64-bit values")
	}
	tdb := testutils.CreateTestDB(t, true)
	t.Cleanup(func() { _ = tdb.Close() })
	data := tdb.SeedTestData(t)
	db := tdb.GetDatabase()
	const bigID = 2147483648
	if _, err := db.Exec(`
		INSERT INTO users (id, email, username, first_name, last_name, is_active)
		VALUES (?, 'big@example.test', 'big', 'Big', 'User', true)
	`, bigID); err != nil {
		t.Fatalf("insert big user: %v", err)
	}
	if _, err := db.Exec(`INSERT INTO milestones (id, name, is_global, workspace_id) VALUES (?, 'Big milestone', false, ?)`, bigID, data.WorkspaceID); err != nil {
		t.Fatalf("insert big milestone: %v", err)
	}
	resolver := services.NewIDResolverService(db)
	users := resolver.ResolveUserNamesExact([]int{data.UserID, bigID})
	if users[bigID] != "Big User" {
		t.Fatalf("big user name = %q, want %q", users[bigID], "Big User")
	}
	milestones := resolver.ResolveMilestoneNames([]int{bigID})
	if milestones[bigID] != "Big milestone" {
		t.Fatalf("big milestone name = %q, want %q", milestones[bigID], "Big milestone")
	}
}
