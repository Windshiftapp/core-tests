//go:build test

package services

import (
	"context"
	"fmt"
	"testing"

	"windshift/internal/testutils"
)

// A portal publishes custom-field definitions for every workflow it serves
// (WI-2335): request forms and form-mode asset reports alike.
func TestGetCustomFieldsForChannelReturnsRequestAndReportFields(t *testing.T) {
	db := newPortalServiceTestDB(t)

	workspaceID := int(testutils.InsertID(t, db, `INSERT INTO workspaces (name, key) VALUES ('Module scope WS', 'MSW')`))
	channelID := int(testutils.InsertID(t, db, `
		INSERT INTO channels (name, type, direction, status, config)
		VALUES ('Module scope portal', 'portal', 'inbound', 'enabled', ?)
	`, fmt.Sprintf(`{"portal_workspace_ids":[%d]}`, workspaceID)))

	requestItemTypeID := int(testutils.InsertID(t, db, `INSERT INTO item_types (name) VALUES ('Module scope request')`))
	reportItemTypeID := int(testutils.InsertID(t, db, `INSERT INTO item_types (name) VALUES ('Module scope report')`))
	configSetID := int(testutils.InsertID(t, db, `INSERT INTO configuration_sets (name) VALUES ('Module scope config')`))
	requestScreenID := int(testutils.InsertID(t, db, `INSERT INTO screens (name) VALUES ('Module scope request screen')`))
	reportScreenID := int(testutils.InsertID(t, db, `INSERT INTO screens (name) VALUES ('Module scope report screen')`))

	if _, err := db.ExecWrite(`INSERT INTO workspace_configuration_sets (workspace_id, configuration_set_id) VALUES (?, ?)`, workspaceID, configSetID); err != nil {
		t.Fatalf("bind workspace configuration set: %v", err)
	}
	for _, binding := range []struct {
		itemTypeID int
		screenID   int
	}{{requestItemTypeID, requestScreenID}, {reportItemTypeID, reportScreenID}} {
		if _, err := db.ExecWrite(`INSERT INTO configuration_set_item_types (configuration_set_id, item_type_id, create_screen_id) VALUES (?, ?, ?)`, configSetID, binding.itemTypeID, binding.screenID); err != nil {
			t.Fatalf("bind item-type screen: %v", err)
		}
	}

	requestFieldID := int(testutils.InsertID(t, db, `INSERT INTO custom_field_definitions (name, field_type, description) VALUES ('Request-only field', 'text', 'request workflow')`))
	reportFieldID := int(testutils.InsertID(t, db, `INSERT INTO custom_field_definitions (name, field_type, description) VALUES ('Report-only field', 'text', 'report workflow')`))
	for _, binding := range []struct {
		screenID int
		fieldID  int
	}{{requestScreenID, requestFieldID}, {reportScreenID, reportFieldID}} {
		if _, err := db.ExecWrite(`INSERT INTO screen_fields (screen_id, field_type, field_identifier) VALUES (?, 'custom', ?)`, binding.screenID, fmt.Sprintf("%d", binding.fieldID)); err != nil {
			t.Fatalf("bind screen field: %v", err)
		}
	}

	requestTypeID := int(testutils.InsertID(t, db, `
		INSERT INTO request_types (channel_id, name, item_type_id, workspace_id, is_active)
		VALUES (?, 'Module scope request type', ?, ?, true)
	`, channelID, requestItemTypeID, workspaceID))
	if _, err := db.ExecWrite(`
		INSERT INTO request_type_fields (request_type_id, field_identifier, field_type, is_required, display_order)
		VALUES (?, ?, 'custom', false, 0)
	`, requestTypeID, fmt.Sprintf("%d", requestFieldID)); err != nil {
		t.Fatalf("insert request type field: %v", err)
	}

	assetSetID := int(testutils.InsertID(t, db, `INSERT INTO asset_management_sets (name) VALUES ('Module scope set')`))
	if _, err := db.ExecWrite(`INSERT INTO asset_set_portal_access (set_id) VALUES (?)`, assetSetID); err != nil {
		t.Fatalf("grant portal access: %v", err)
	}
	assetReportID := int(testutils.InsertID(t, db, `
		INSERT INTO asset_reports (channel_id, asset_set_id, name, cql_query, run_mode, item_type_id, workspace_id, is_active)
		VALUES (?, ?, 'Module scope report', 'status = "Active"', 'form', ?, ?, true)
	`, channelID, assetSetID, reportItemTypeID, workspaceID))
	if _, err := db.ExecWrite(`
		INSERT INTO asset_report_fields (asset_report_id, field_identifier, field_type, is_required, display_order)
		VALUES (?, ?, 'custom', false, 0)
	`, assetReportID, fmt.Sprintf("%d", reportFieldID)); err != nil {
		t.Fatalf("insert asset report field: %v", err)
	}

	fields, err := NewPortalService(db).GetCustomFieldsForChannel(context.Background(), channelID, nil, nil, true)
	if err != nil {
		t.Fatalf("GetCustomFieldsForChannel: %v", err)
	}
	got := map[int]bool{}
	for _, field := range fields {
		got[field.ID] = true
	}
	if !got[requestFieldID] || !got[reportFieldID] {
		t.Fatalf("fields = %v, want both the request field %d and the report field %d", got, requestFieldID, reportFieldID)
	}
}
