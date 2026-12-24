//go:build test

package repository

import (
	"context"
	"fmt"
	"strconv"
	"testing"
	"time"

	"windshift/internal/database"
	"windshift/internal/models"
	"windshift/internal/testutils"
)

type projectionLookups struct {
	workspaceID   int
	itemTypeID    int
	statusID      int
	priorityID    int
	iterationID   int
	projectID     int
	timeProjectID int
	assigneeID    int
	creatorID     int
	teamID        int
}

func seedProjectionLookups(t *testing.T, db database.Database) projectionLookups {
	t.Helper()
	var lookups projectionLookups
	lookups.workspaceID = testutils.InsertID(t, db, `
		INSERT INTO workspaces (name, key, description, active)
		VALUES ('Projection Workspace', 'PRJ', '', true)`)

	lookups.itemTypeID = testutils.InsertID(t, db, `
		INSERT INTO item_types (name, builtin_key, icon, color)
		VALUES ('Projection Type', 'projection_type', 'circle', '#123456')`)

	categoryID := testutils.InsertID(t, db, `
		INSERT INTO status_categories (name, color, is_completed)
		VALUES ('Projection Category', '#abcdef', true)`)
	lookups.statusID = testutils.InsertID(t, db, `
		INSERT INTO statuses (name, builtin_key, category_id)
		VALUES ('Projection Status', 'projection_done', ?)`, categoryID)

	lookups.priorityID = testutils.InsertID(t, db, `
		INSERT INTO priorities (name, builtin_key, icon, color)
		VALUES ('Urgent', 'projection_urgent', 'flame', '#ff0000')`)

	lookups.iterationID = testutils.InsertID(t, db, `
		INSERT INTO iterations (name, start_date, end_date, workspace_id)
		VALUES ('Iter 42', '2026-01-01', '2026-12-31', ?)`, lookups.workspaceID)

	lookups.projectID = testutils.InsertID(t, db, `INSERT INTO time_projects (name) VALUES ('Main Project')`)
	lookups.timeProjectID = testutils.InsertID(t, db, `INSERT INTO time_projects (name) VALUES ('Time Project')`)

	lookups.assigneeID = testutils.InsertID(t, db, `
		INSERT INTO users (email, username, first_name, last_name, avatar_url, password_hash, is_active)
		VALUES ('ada@example.com', 'ada', 'Ada', 'Lovelace', 'https://example.com/ada.png', 'x', true)`)
	lookups.creatorID = testutils.InsertID(t, db, `
		INSERT INTO users (email, username, first_name, last_name, password_hash, is_active)
		VALUES ('grace@example.com', 'grace', 'Grace', 'Hopper', 'x', true)`)

	lookups.teamID = testutils.InsertID(t, db, `
		INSERT INTO teams (name, color, avatar_url)
		VALUES ('Core Team', '#00ff00', 'https://example.com/team.png')`)
	return lookups
}

func insertProjectionItem(t *testing.T, db database.Database, lookups projectionLookups, number int, title string, parentID *int) int {
	t.Helper()
	createdAt := time.Now().UTC().Add(-time.Duration(number) * time.Hour).Truncate(time.Second)
	return testutils.InsertID(t, db, `
		INSERT INTO items (
			workspace_id, workspace_item_number, item_type_id, title, description,
			status_id, priority_id, iteration_id, project_id, time_project_id,
			assignee_id, creator_id, team_id, parent_id, frac_index, created_at, updated_at
		) VALUES (?, ?, ?, ?, 'Full body', ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		lookups.workspaceID, number, lookups.itemTypeID, title,
		lookups.statusID, lookups.priorityID, lookups.iterationID, lookups.projectID, lookups.timeProjectID,
		lookups.assigneeID, lookups.creatorID, lookups.teamID, parentID,
		fmt.Sprintf("0|a%08dz", number), createdAt, createdAt)
}

func assertHydratedProjection(t *testing.T, item models.Item, itemID int, transitionedAt time.Time) {
	t.Helper()
	if item.ID != itemID {
		t.Fatalf("item id = %d, want %d", item.ID, itemID)
	}
	assertItemField(t, "workspace_name", item.WorkspaceName, "Projection Workspace")
	assertItemField(t, "workspace_key", item.WorkspaceKey, "PRJ")
	assertItemField(t, "item_type_name", item.ItemTypeName, "Projection Type")
	assertItemField(t, "item_type_builtin_key", item.ItemTypeBuiltinKey, "projection_type")
	assertItemField(t, "item_type_icon", item.ItemTypeIcon, "circle")
	assertItemField(t, "item_type_color", item.ItemTypeColor, "#123456")
	assertItemField(t, "parent_title", item.ParentTitle, "Projection root")
	if item.ParentWorkspaceItemNumber == nil || *item.ParentWorkspaceItemNumber != 1 {
		t.Errorf("parent_workspace_item_number = %v, want 1", item.ParentWorkspaceItemNumber)
	}
	assertItemField(t, "iteration_name", item.IterationName, "Iter 42")
	assertItemField(t, "iteration_end_date", item.IterationEndDate, "2026-12-31")
	assertItemField(t, "project_name", item.ProjectName, "Main Project")
	assertItemField(t, "time_project_name", item.TimeProjectName, "Time Project")
	assertItemField(t, "assignee_name", item.AssigneeName, "Ada Lovelace")
	assertItemField(t, "assignee_email", item.AssigneeEmail, "ada@example.com")
	assertItemField(t, "assignee_avatar", item.AssigneeAvatar, "https://example.com/ada.png")
	assertItemField(t, "creator_name", item.CreatorName, "Grace Hopper")
	assertItemField(t, "creator_email", item.CreatorEmail, "grace@example.com")
	assertItemField(t, "status_name", item.StatusName, "Projection Status")
	assertItemField(t, "status_builtin_key", item.StatusBuiltinKey, "projection_done")
	assertItemField(t, "status_color", item.StatusColor, "#abcdef")
	assertItemField(t, "priority_name", item.PriorityName, "Urgent")
	assertItemField(t, "priority_builtin_key", item.PriorityBuiltinKey, "projection_urgent")
	assertItemField(t, "priority_icon", item.PriorityIcon, "flame")
	assertItemField(t, "priority_color", item.PriorityColor, "#ff0000")
	assertItemField(t, "team_name", item.TeamName, "Core Team")
	assertItemField(t, "team_color", item.TeamColor, "#00ff00")
	assertItemField(t, "team_avatar", item.TeamAvatarURL, "https://example.com/team.png")
	if item.StatusSince == nil || !item.StatusSince.Equal(transitionedAt) {
		t.Errorf("status_since = %v, want %v", item.StatusSince, transitionedAt)
	}
	if item.CompletedAt == nil || !item.CompletedAt.Equal(transitionedAt) {
		t.Errorf("completed_at = %v, want %v for a completed status", item.CompletedAt, transitionedAt)
	}
}

// Full and summary pages must agree on the display fields across join groups.
func TestFindAllWithDetailsHydratesDisplayLookups(t *testing.T) {
	tdb := testutils.CreateTestDB(t, true)
	defer tdb.Close()
	db := tdb.GetDatabase()
	lookups := seedProjectionLookups(t, db)

	parentID := insertProjectionItem(t, db, lookups, 1, "Projection root", nil)
	itemID := insertProjectionItem(t, db, lookups, 2, "Hydrated item", &parentID)
	transitionedAt := time.Now().UTC().Add(-24 * time.Hour).Truncate(time.Second)
	if _, err := db.ExecWrite(`
		INSERT INTO item_history (item_id, user_id, field_name, old_value, new_value, changed_at)
		VALUES (?, ?, 'status_id', NULL, ?, ?)`,
		itemID, lookups.creatorID, strconv.Itoa(lookups.statusID), transitionedAt); err != nil {
		t.Fatalf("insert status history: %v", err)
	}

	repository := NewItemRepository(db)
	for _, limit := range []int{50, 1000} {
		for _, omitDescriptions := range []bool{false, true} {
			name := fmt.Sprintf("limit=%d summary=%v", limit, omitDescriptions)
			t.Run(name, func(t *testing.T) {
				params := ItemListParams{
					WorkspaceIDs:     []int{lookups.workspaceID},
					Pagination:       PaginationParams{Limit: limit},
					OmitDescriptions: omitDescriptions,
				}
				items, total, err := repository.FindAllWithDetailsContext(context.Background(), params)
				if err != nil {
					t.Fatalf("list items: %v", err)
				}
				if total != 2 || len(items) != 2 {
					t.Fatalf("items = %d (total %d), want 2", len(items), total)
				}
				item := items[1]
				assertHydratedProjection(t, item, itemID, transitionedAt)
				if omitDescriptions {
					assertItemField(t, "summary description", item.Description, "")
				} else {
					assertItemField(t, "description", item.Description, "Full body")
				}
			})
		}
	}
}

// Items without lookup rows must hydrate as empty display strings and nil
// pointers, and the status fallback must still apply.
func TestFindAllWithDetailsHydratesMissingLookupsAsEmpty(t *testing.T) {
	tdb := testutils.CreateTestDB(t, true)
	defer tdb.Close()
	db := tdb.GetDatabase()

	workspaceID := testutils.InsertID(t, db, `
		INSERT INTO workspaces (name, key, description, active)
		VALUES ('Bare Workspace', 'BARE', '', true)`)
	createdAt := time.Now().UTC().Add(-time.Hour).Truncate(time.Second)
	itemID := testutils.InsertID(t, db, `
		INSERT INTO items (workspace_id, workspace_item_number, title, description, frac_index, created_at, updated_at)
		VALUES (?, 1, 'Bare item', '', 'a0', ?, ?)`,
		workspaceID, createdAt, createdAt)

	for _, limit := range []int{50, 1000} {
		t.Run(fmt.Sprintf("limit=%d", limit), func(t *testing.T) {
			items, total, err := NewItemRepository(db).FindAllWithDetailsContext(context.Background(), ItemListParams{
				WorkspaceIDs: []int{workspaceID},
				Pagination:   PaginationParams{Limit: limit},
			})
			if err != nil {
				t.Fatalf("list items: %v", err)
			}
			if total != 1 || len(items) != 1 || items[0].ID != itemID {
				t.Fatalf("items = %d (total %d), want the bare item", len(items), total)
			}
			item := items[0]
			for name, value := range map[string]string{
				"item_type_name":        item.ItemTypeName,
				"item_type_builtin_key": item.ItemTypeBuiltinKey,
				"item_type_icon":        item.ItemTypeIcon,
				"item_type_color":       item.ItemTypeColor,
				"parent_title":          item.ParentTitle,
				"iteration_name":        item.IterationName,
				"iteration_end_date":    item.IterationEndDate,
				"project_name":          item.ProjectName,
				"time_project_name":     item.TimeProjectName,
				"assignee_name":         item.AssigneeName,
				"assignee_email":        item.AssigneeEmail,
				"assignee_avatar":       item.AssigneeAvatar,
				"creator_name":          item.CreatorName,
				"creator_email":         item.CreatorEmail,
				"status_name":           item.StatusName,
				"status_builtin_key":    item.StatusBuiltinKey,
				"status_color":          item.StatusColor,
				"priority_name":         item.PriorityName,
				"priority_builtin_key":  item.PriorityBuiltinKey,
				"priority_icon":         item.PriorityIcon,
				"priority_color":        item.PriorityColor,
				"team_name":             item.TeamName,
				"team_color":            item.TeamColor,
				"team_avatar":           item.TeamAvatarURL,
			} {
				if value != "" {
					t.Errorf("%s = %q, want empty for a missing lookup", name, value)
				}
			}
			if item.ParentWorkspaceItemNumber != nil {
				t.Errorf("parent_workspace_item_number = %v, want nil", item.ParentWorkspaceItemNumber)
			}
			if item.StatusSince == nil || !item.StatusSince.Equal(createdAt) {
				t.Errorf("status_since = %v, want the created_at fallback %v", item.StatusSince, createdAt)
			}
			if item.CompletedAt != nil {
				t.Errorf("completed_at = %v, want nil without a completed status", item.CompletedAt)
			}
		})
	}
}

func TestItemListCanSortByUnprojectedRank(t *testing.T) {
	tdb := testutils.CreateTestDB(t, true)
	defer tdb.Close()
	db := tdb.GetDatabase()
	lookups := seedProjectionLookups(t, db)
	a := insertProjectionItem(t, db, lookups, 1, "A", nil)
	b := insertProjectionItem(t, db, lookups, 2, "B", nil)
	if _, err := db.ExecWrite(`UPDATE items SET rank = CASE WHEN id = ? THEN 'b' ELSE 'a' END WHERE workspace_id = ?`, a, lookups.workspaceID); err != nil {
		t.Fatal(err)
	}
	items, _, err := NewItemRepository(db).FindAllWithDetailsContext(context.Background(), ItemListParams{
		WorkspaceIDs: []int{lookups.workspaceID}, Filters: ItemFilters{WorkspaceID: &lookups.workspaceID},
		SortBy: "rank", SortAsc: true, Pagination: PaginationParams{Limit: 2},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 2 || items[0].ID != b || items[1].ID != a {
		t.Fatalf("ranked page = %v, want IDs %d, %d", items, b, a)
	}
}

// Check that hydration preserves per-root metadata and item order.
func TestHierarchyDescendantsHydratesDisplayLookupsAcrossRoots(t *testing.T) {
	tdb := testutils.CreateTestDB(t, true)
	defer tdb.Close()
	db := tdb.GetDatabase()
	lookups := seedProjectionLookups(t, db)

	number := 1
	rootIDs := make([]int, 0, 12)
	for root := 0; root < 12; root++ {
		rootID := insertProjectionItem(t, db, lookups, number, fmt.Sprintf("root-%d", root), nil)
		number++
		rootIDs = append(rootIDs, rootID)
		for child := 0; child < 50; child++ {
			insertProjectionItem(t, db, lookups, number, fmt.Sprintf("child-%d-%d", root, child), &rootID)
			number++
		}
	}

	repository := NewItemRepository(db)
	for _, tc := range []struct {
		name     string
		roots    []int
		perRoot  int
		wantRows int
	}{
		{name: "truncated roots", roots: rootIDs[:3], perRoot: 10, wantRows: 30},
		{name: "complete roots", roots: rootIDs, perRoot: 50, wantRows: 600},
	} {
		t.Run(tc.name, func(t *testing.T) {
			groups, err := repository.HierarchyDescendantsContext(context.Background(), HierarchyReadParams{
				RootIDs:      tc.roots,
				WorkspaceIDs: []int{lookups.workspaceID},
				PerRootLimit: tc.perRoot,
			})
			if err != nil {
				t.Fatalf("hierarchy descendants: %v", err)
			}
			if len(groups) != len(tc.roots) {
				t.Fatalf("groups = %d, want %d", len(groups), len(tc.roots))
			}
			total := 0
			seen := make(map[int]bool, tc.wantRows)
			for root, group := range groups {
				if group.RootID != tc.roots[root] || group.Total != 50 || group.HasMore != (tc.perRoot < 50) || len(group.Items) != tc.perRoot {
					t.Fatalf("root %d: got id=%d total=%d hasMore=%t items=%d", root, group.RootID, group.Total, group.HasMore, len(group.Items))
				}
				for child, descendant := range group.Items {
					assertItemField(t, "child title", descendant.Title, fmt.Sprintf("child-%d-%d", root, child))
					total++
					if seen[descendant.ID] {
						t.Errorf("descendant %d returned more than once", descendant.ID)
					}
					seen[descendant.ID] = true
					if descendant.Depth != 1 {
						t.Errorf("descendant %d depth = %d, want 1", descendant.ID, descendant.Depth)
					}
					assertItemField(t, "status_name", descendant.StatusName, "Projection Status")
					assertItemField(t, "priority_name", descendant.PriorityName, "Urgent")
					assertItemField(t, "assignee_name", descendant.AssigneeName, "Ada Lovelace")
					assertItemField(t, "team_name", descendant.TeamName, "Core Team")
					assertItemField(t, "item_type_name", descendant.ItemTypeName, "Projection Type")
					assertItemField(t, "iteration_end_date", descendant.IterationEndDate, "2026-12-31")
					if descendant.ParentTitle == "" {
						t.Errorf("descendant %d has no parent title", descendant.ID)
					}
				}
			}
			if total != tc.wantRows {
				t.Fatalf("descendants = %d, want %d", total, tc.wantRows)
			}
		})
	}
}

func assertItemField(t *testing.T, name, got, want string) {
	t.Helper()
	if got != want {
		t.Errorf("%s = %q, want %q", name, got, want)
	}
}
