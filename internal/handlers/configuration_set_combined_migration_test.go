//go:build test

package handlers

import (
	"net/http"
	"testing"

	"windshift/internal/models"
	"windshift/internal/testutils"
)

func TestComprehensiveMigrationPreservesSourceTypeStatusMembership(t *testing.T) {
	for _, conflict := range []bool{false, true} {
		t.Run(map[bool]string{false: "merge", true: "rollback"}[conflict], func(t *testing.T) {
			tdb := testutils.CreateTestDB(t, true)
			defer tdb.Close()
			workspace := createTestWorkspace(t, tdb, "Combined", "COMB")
			outside := createTestWorkspace(t, tdb, "Outside", "OUT")
			a := createMigrationItemType(t, tdb, "Source A", 2)
			b := createMigrationItemType(t, tdb, "Source B", 2)
			target := createMigrationItemType(t, tdb, "Target", 2)
			oldStatus := createTestStatus(t, tdb, "Source status")
			first := createTestStatus(t, tdb, "First target status")
			second := createTestStatus(t, tdb, "Second target status")
			third := createTestStatus(t, tdb, "Unchanged type target status")
			oldWorkflow := createTestWorkflow(t, tdb, "Source workflow")
			workflow := createTestWorkflow(t, tdb, "Target workflow")
			linkStatusToWorkflow(t, tdb, oldWorkflow, oldStatus)
			for _, status := range []int{first, second, third} {
				linkStatusToWorkflow(t, tdb, workflow, status)
			}
			sourceSet := insertConfigSet(t, tdb, "Source set", oldWorkflow)
			targetSet := insertConfigSet(t, tdb, "Target set", workflow)
			attachWorkspaceToConfigSet(t, tdb, workspace, sourceSet)
			if _, err := tdb.Exec(`INSERT INTO configuration_set_item_types (configuration_set_id, item_type_id, created_at) VALUES (?, ?, CURRENT_TIMESTAMP)`, targetSet, target); err != nil {
				t.Fatal(err)
			}
			// Migration fixtures deliberately stage source types/statuses that the
			// destination configuration would reject through normal item creation.
			ids := []int{}
			for i, itemType := range []int{a, b, target} {
				id := insertTypedItem(t, tdb, workspace, itemType, i+1)
				if _, err := tdb.Exec(`UPDATE items SET status_id = ? WHERE id = ?`, oldStatus, id); err != nil {
					t.Fatal(err)
				}
				ids = append(ids, id)
			}
			outsideItem := insertTypedItem(t, tdb, outside, a, 1)
			if _, err := tdb.Exec(`UPDATE items SET status_id = ? WHERE id = ?`, oldStatus, outsideItem); err != nil {
				t.Fatal(err)
			}
			req := models.ComprehensiveMigrationRequest{
				OldConfigurationSetID: sourceSet, NewConfigurationSetID: targetSet,
				WorkspaceIDs: []int{workspace}, AttachAfterMigration: true,
				ItemTypeMappings: []models.ItemTypeMigrationMapping{{FromItemTypeID: &a, ToItemTypeID: target}, {FromItemTypeID: &b, ToItemTypeID: target}},
				StatusMappings: []models.StatusMigrationMapping{
					{FromStatusID: &oldStatus, ItemTypeID: &a, ToStatusID: first},
					{FromStatusID: &oldStatus, ItemTypeID: &b, ToStatusID: second},
					{FromStatusID: &oldStatus, ItemTypeID: &target, ToStatusID: third},
				},
			}
			if conflict {
				req.OldConfigurationSetID = insertConfigSet(t, tdb, "Stale source", oldWorkflow)
			}
			handler := newConfigSetTestHandler(tdb)
			r := testutils.CreateJSONRequest(t, http.MethodPost, "/api/v2/configuration-sets/migrate", req)
			rr := testutils.ExecuteAuthenticatedRequest(t, handler.ExecuteComprehensiveMigration, r, nil)
			wantTypes, wantStatuses, wantSet := []int{target, target, target}, []int{first, second, third}, targetSet
			if conflict {
				rr.AssertStatusCode(http.StatusConflict)
				wantTypes, wantStatuses, wantSet = []int{a, b, target}, []int{oldStatus, oldStatus, oldStatus}, sourceSet
				var history int
				if err := tdb.QueryRow(`SELECT COUNT(*) FROM item_history WHERE item_id IN (?, ?, ?)`, ids[0], ids[1], ids[2]).Scan(&history); err != nil {
					t.Fatal(err)
				}
				if history != 0 {
					t.Fatalf("history survived rollback: %d", history)
				}
			} else {
				rr.AssertStatusCode(http.StatusOK)
				var body struct {
					Details struct {
						Types    int `json:"item_types_migrated"`
						Statuses int `json:"statuses_migrated"`
					} `json:"details"`
				}
				rr.AssertJSONResponse(&body)
				if body.Details.Types != 2 || body.Details.Statuses != 3 {
					t.Fatalf("migration counts = %+v", body.Details)
				}
			}
			for i, id := range ids {
				var itemType, status int
				if err := tdb.QueryRow(`SELECT item_type_id, status_id FROM items WHERE id = ?`, id).Scan(&itemType, &status); err != nil {
					t.Fatal(err)
				}
				if itemType != wantTypes[i] || status != wantStatuses[i] {
					t.Errorf("item %d = type %d/status %d, want %d/%d", id, itemType, status, wantTypes[i], wantStatuses[i])
				}
			}
			var attached int
			if err := tdb.QueryRow(`SELECT configuration_set_id FROM workspace_configuration_sets WHERE workspace_id = ?`, workspace).Scan(&attached); err != nil {
				t.Fatal(err)
			}
			if attached != wantSet {
				t.Fatalf("attached = %d, want %d", attached, wantSet)
			}
			var outsideType, outsideStatus int
			if err := tdb.QueryRow(`SELECT item_type_id, status_id FROM items WHERE id = ?`, outsideItem).Scan(&outsideType, &outsideStatus); err != nil {
				t.Fatal(err)
			}
			if outsideType != a || outsideStatus != oldStatus {
				t.Fatal("migration changed another workspace")
			}
		})
	}
}

func TestComprehensiveMigrationValidatesFinalTypeWorkflow(t *testing.T) {
	for _, mode := range []string{"final override", "reject source workflow", "missing final mapping"} {
		t.Run(mode, func(t *testing.T) {
			valid := mode == "final override"
			tdb := testutils.CreateTestDB(t, true)
			defer tdb.Close()
			workspace := createTestWorkspace(t, tdb, "Override", "OVER")
			source := createMigrationItemType(t, tdb, "Old type", 2)
			target := createMigrationItemType(t, tdb, "Final type", 2)
			oldStatus := createTestStatus(t, tdb, "Old workflow status")
			newStatus := createTestStatus(t, tdb, "Final workflow status")
			oldWorkflow := createTestWorkflow(t, tdb, "Default workflow")
			finalWorkflow := createTestWorkflow(t, tdb, "Final override workflow")
			linkStatusToWorkflow(t, tdb, oldWorkflow, oldStatus)
			linkStatusToWorkflow(t, tdb, finalWorkflow, newStatus)
			oldSet := insertConfigSet(t, tdb, "Old set", oldWorkflow)
			newSet := insertConfigSet(t, tdb, "New set", oldWorkflow)
			attachWorkspaceToConfigSet(t, tdb, workspace, oldSet)
			if _, err := tdb.Exec(`INSERT INTO configuration_set_item_types (configuration_set_id, item_type_id, workflow_id, created_at) VALUES (?, ?, ?, CURRENT_TIMESTAMP)`, newSet, target, finalWorkflow); err != nil {
				t.Fatal(err)
			}
			id := insertTypedItem(t, tdb, workspace, source, 1)
			if _, err := tdb.Exec(`UPDATE items SET status_id = ? WHERE id = ?`, oldStatus, id); err != nil {
				t.Fatal(err)
			}
			toStatus := newStatus
			if !valid {
				toStatus = oldStatus
			}
			request := models.ComprehensiveMigrationRequest{
				OldConfigurationSetID: oldSet, NewConfigurationSetID: newSet, WorkspaceIDs: []int{workspace}, AttachAfterMigration: true,
				ItemTypeMappings: []models.ItemTypeMigrationMapping{{FromItemTypeID: &source, ToItemTypeID: target}},
				StatusMappings:   []models.StatusMigrationMapping{{FromStatusID: &oldStatus, ItemTypeID: &source, ToStatusID: toStatus}},
			}
			if mode == "missing final mapping" {
				request.StatusMappings = nil
			}
			handler := newConfigSetTestHandler(tdb)
			rr := testutils.ExecuteAuthenticatedRequest(t, handler.ExecuteComprehensiveMigration, testutils.CreateJSONRequest(t, http.MethodPost, "/api/v2/configuration-sets/migrate", request), nil)
			wantType, wantStatus, wantConfig := target, newStatus, newSet
			if valid {
				rr.AssertStatusCode(http.StatusOK)
			} else {
				if mode == "missing final mapping" {
					rr.AssertStatusCode(http.StatusConflict)
				} else {
					rr.AssertStatusCode(http.StatusBadRequest)
				}
				wantType, wantStatus, wantConfig = source, oldStatus, oldSet
			}
			var itemType, status, attached int
			if err := tdb.QueryRow(`SELECT item_type_id, status_id FROM items WHERE id = ?`, id).Scan(&itemType, &status); err != nil {
				t.Fatal(err)
			}
			if err := tdb.QueryRow(`SELECT configuration_set_id FROM workspace_configuration_sets WHERE workspace_id = ?`, workspace).Scan(&attached); err != nil {
				t.Fatal(err)
			}
			if itemType != wantType || status != wantStatus || attached != wantConfig {
				t.Fatalf("final state = %d/%d/%d, want %d/%d/%d", itemType, status, attached, wantType, wantStatus, wantConfig)
			}
		})
	}
}
