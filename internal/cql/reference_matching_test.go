//go:build test

package cql_test

import (
	"fmt"
	"testing"

	"windshift/internal/cql"
	"windshift/internal/repository"
	"windshift/internal/services"
	"windshift/internal/testutils"
)

func TestReferenceListsMatchComparisons(t *testing.T) {
	t.Parallel()
	db := testutils.CreateTestDB(t, true)
	t.Cleanup(func() { _ = db.Close() })
	execFixture(t, db, `INSERT INTO workspaces (id,key,name) VALUES (1,'PROJ','Project'),(2,'ALT','Other')`)
	execFixture(t, db, `INSERT INTO teams (id,name) VALUES (71,'Support'),(72,'Support Crew'),(73,'71')`)
	execFixture(t, db, `INSERT INTO time_projects (id,name) VALUES (71,'Support'),(72,'Support Crew'),(73,'71')`)
	execFixture(t, db, `INSERT INTO item_types (id,name) VALUES (71,'Support'),(72,'Support Crew'),(73,'71')`)
	for _, ref := range []struct {
		id   int
		name string
	}{{71, "Support"}, {72, "Support Crew"}, {73, "71"}} {
		execFixture(t, db, `INSERT INTO iterations (id,name,workspace_id,start_date,end_date) VALUES (?,?,1,'2026-01-01','2026-01-20')`, ref.id, ref.name)
	}
	var parents, children [3]int
	for i, parent := range []services.ItemCreationParams{
		{WorkspaceID: 1, Title: "First", PinnedItemNumber: new(11)},
		{WorkspaceID: 1, Title: "Second", PinnedItemNumber: new(12)},
		{WorkspaceID: 2, Title: "Other", PinnedItemNumber: new(12)},
	} {
		parents[i] = int(createFilterItem(t, db, parent))
	}
	createFilterItem(t, db, services.ItemCreationParams{WorkspaceID: 1, Title: "Unassigned"})
	// Legacy rows without a type must not match negative comparisons either.
	execFixture(t, db, `UPDATE items SET item_type_id = NULL`)
	for i, parent := range parents {
		id := 71 + i
		children[i] = int(createFilterItem(t, db, services.ItemCreationParams{
			WorkspaceID: 1, Title: "Child", ParentID: &parent,
			ItemTypeID: &id, IterationID: &id, ProjectID: &id, TimeProjectID: &id, TeamID: &id,
		}))
	}
	first, second, third := children[0], children[1], children[2]
	check := func(query string, want ...int) {
		t.Run(query, func(t *testing.T) {
			where, args, err := cql.NewEvaluator(nil, nil, db.Engine).WithParentWorkspaceScope([]int{1, 2}).EvaluateToSQL(query)
			if err != nil {
				t.Fatal(err)
			}
			sql := "SELECT i.id " + repository.ItemListFilterFromClause() + " WHERE " + where
			assertMatchingIDs(t, matchingReferenceIDs(t, db, sql, args), want)
		})
	}
	for _, field := range []string{"itemType", "iterationId", "project_id", "timeProject", "team", "parent"} {
		number, name := "71", `"Support Crew"`
		if field == "parent" {
			number = fmt.Sprint(parents[0])
			name = `"PROJ-12"`
		}
		check(field+` = `+number+` OR `+field+` = `+name, first, second)
		check(field+` != `+number+` AND `+field+` != `+name, third)
		for _, list := range []string{`(` + number + `, ` + name + `)`, `(` + name + `, ` + number + `)`} {
			check(field+` IN `+list, first, second)
			check(field+` NOT IN `+list, third)
		}
		check(field+` IN (`+number+`, "missing")`, first)
		check(field+` NOT IN (`+number+`, "missing")`, second, third)
		if field != "parent" {
			check(field+` IN ("71")`, third)
		}
	}
	check(`team_id = "Support Crew"`, second)
	check(`teamId <> "Support"`, second, third)
	check(`parent_id = "First"`)
	check(`parentId = "12"`)
	check(`parent = 12`)
	check(`parent = "proj-12"`, second)
	check(`item_type_id IN (71, "support crew")`, first, second)
}

func TestUserReferenceStorageAndOperands(t *testing.T) {
	t.Parallel()
	db := testutils.CreateTestDB(t, true)
	t.Cleanup(func() { _ = db.Close() })
	execFixture(t, db, `INSERT INTO workspaces (id,key,name) VALUES (1,'PROJ','Project')`)
	execFixture(t, db, `INSERT INTO users (id,username,email,first_name,last_name) VALUES
		(7,'jane','jane@test.com','Jane','Doe'),(8,'reporter','rep@test.com','Jo_','50%'),(9,'john','john@test.com','John','Smith')`)
	execFixture(t, db, `INSERT INTO groups (id,name) VALUES (1,'Review Board')`)
	execFixture(t, db, `INSERT INTO group_members (group_id,user_id) VALUES (1,8)`)
	for _, item := range []services.ItemCreationParams{
		{WorkspaceID: 1, Title: "Scalar", AssigneeID: new(7), ReporterID: new(7), CreatorID: new(7), CustomFieldValuesJSON: `{"41":7}`},
		{WorkspaceID: 1, Title: "Nested", AssigneeID: new(8), ReporterID: new(9), CreatorID: new(8), CustomFieldValuesJSON: `{"41":{"id":8,"name":"Old"}}`},
		{WorkspaceID: 1, Title: "Legacy", AssigneeID: new(9), ReporterID: new(9), CreatorID: new(9), CustomFieldValuesJSON: `{"Reviewer":"9"}`},
		{WorkspaceID: 1, Title: "Empty", CustomFieldValuesJSON: `{}`},
	} {
		createFilterItem(t, db, item)
	}
	execFixture(t, db, `INSERT INTO asset_management_sets (id,name) VALUES (1,'Office')`)
	execFixture(t, db, `INSERT INTO asset_types (id,set_id,name) VALUES (1,1,'Desk')`)
	execFixture(t, db, `INSERT INTO assets (id,set_id,asset_type_id,title,created_by,custom_field_values)
		SELECT id,1,1,title,creator_id,custom_field_values FROM items`)
	fields := cql.CustomFieldMap{"reviewer": {ID: 41, Kind: cql.CFKindReference, FieldType: "user"}}
	for _, asset := range []bool{false, true} {
		evaluate := cql.NewEvaluator(nil, fields, db.Engine).EvaluateToSQL
		from := "SELECT i.id FROM items i WHERE "
		if asset {
			evaluate = cql.NewAssetEvaluator(nil, nil, fields, nil, db.Engine).EvaluateToSQL
			from = "SELECT a.id FROM assets a WHERE "
		}
		check := func(query string, want ...int) {
			t.Run(fmt.Sprintf("asset=%t/%s", asset, query), func(t *testing.T) {
				where, args, err := evaluate(cql.SubstituteFunctions(query, cql.UserContext(7)))
				if err != nil {
					t.Fatal(err)
				}
				assertMatchingIDs(t, matchingReferenceIDs(t, db, from+where, args), want)
			})
		}
		for _, field := range []string{"creatorId", "cf_Reviewer"} {
			check(field+` IN (currentUser(), "Review Board")`, 1, 2)
			check(field+` NOT IN ("rep@test.com", 7)`, 3)
			check(field+` != "Jane Doe" AND `+field+` != 8`, 3)
			check(field+` = jane`, 1)
			check(field+` ~ "%"`, 2)
			check(field+` ~ "_"`, 2)
		}
		check(`cfid_41 = "Jo_ 50%"`, 2)
		check(`Reviewer = currentUser()`, 1)
		if asset {
			check(`created_by IN (8, "Jane Doe")`, 1, 2)
		} else {
			check(`assignee = reporter`, 1, 3)
			check(`assignee = "reporter"`, 2)
			check(`assignee_id = Reviewer`, 1, 2, 3)
			check(`Reviewer = reporter`, 1, 3)
			check(`reporter_id NOT IN (8, jane)`, 2, 3)
		}
	}
}
