//go:build test

package cql_test

import (
	"testing"

	"windshift/internal/cql"
	"windshift/internal/repository"
	"windshift/internal/services"
	"windshift/internal/testutils"
)

func TestCascadingSelectFiltersItemsAndAssets(t *testing.T) {
	t.Parallel()
	db := testutils.CreateTestDB(t, true)
	t.Cleanup(func() { _ = db.Close() })
	execFixture(t, db, `INSERT INTO custom_field_definitions (id,name,field_type,options) VALUES
		(41,'Region','cascading_select','{"next_id":5,"items":[{"id":1,"label":"Sales"},{"id":2,"label":"EU","parent_id":1},{"id":3,"label":"Support"},{"id":4,"label":"EU","parent_id":3}]}')`)
	execFixture(t, db, `INSERT INTO workspaces (id,key,name) VALUES (1,'PROJ','Project')`)
	execFixture(t, db, `INSERT INTO users (id,username,email,first_name,last_name) VALUES (7,'jane','jane@test.com','Jane','Doe')`)
	for _, item := range []services.ItemCreationParams{
		{WorkspaceID: 1, Title: "Parent", CustomFieldValuesJSON: `{"41":1}`},
		{WorkspaceID: 1, Title: "Child", CustomFieldValuesJSON: `{"41":2}`},
		{WorkspaceID: 1, Title: "Other", CustomFieldValuesJSON: `{"41":4}`},
	} {
		createFilterItem(t, db, item)
	}
	execFixture(t, db, `INSERT INTO asset_management_sets (id,name) VALUES (1,'Office')`)
	execFixture(t, db, `INSERT INTO asset_types (id,set_id,name) VALUES (1,1,'Desk')`)
	execFixture(t, db, `INSERT INTO asset_type_fields (asset_type_id,custom_field_id) VALUES (1,41)`)
	execFixture(t, db, `INSERT INTO assets (id,set_id,asset_type_id,title,created_by,custom_field_values)
		SELECT id,1,1,title,7,custom_field_values FROM items`)
	items, err := repository.NewItemRepository(db).GetCQLCustomFieldMap()
	if err != nil {
		t.Fatal(err)
	}
	assets, err := repository.NewAssetRepository(db).GetCQLCustomFieldMap(1)
	if err != nil {
		t.Fatal(err)
	}
	for from, evaluate := range map[string]func(string) (string, []any, error){
		"SELECT i.id FROM items i WHERE ":  cql.NewEvaluator(nil, items, db.Engine).EvaluateToSQL,
		"SELECT a.id FROM assets a WHERE ": cql.NewAssetEvaluator(nil, nil, assets, nil, db.Engine).EvaluateToSQL,
	} {
		for query, want := range map[string][]int{
			"cf_Region = 1":        {1, 2},
			"cfid_41 != 1":         {3},
			"cf_Region IN (1,2)":   {1, 2},
			"cf_Region NOT IN (3)": {1, 2},
			"cf_Region = 2":        {2},
		} {
			t.Run(from+query, func(t *testing.T) {
				where, args, err := evaluate(query)
				if err != nil {
					t.Fatal(err)
				}
				assertMatchingIDs(t, matchingReferenceIDs(t, db, from+where, args), want)
			})
		}
	}
}
