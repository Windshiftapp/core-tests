//go:build test

package services

import (
	"context"
	"fmt"
	"path/filepath"
	"strconv"
	"testing"

	"windshift/internal/database"
)

// newAssetFieldFixture builds a minimal channel/workspace/item-type/screen
// stack with one asset custom field on the create screen and one request type
// bound to it. channelType selects the channel's workspace config key.
func newAssetFieldFixture(t *testing.T, channelType string) (database.Database, int, int) {
	t.Helper()

	db, err := database.NewSQLiteDB(filepath.Join(t.TempDir(), "asset-fields.db"))
	if err != nil {
		t.Fatalf("NewSQLiteDB: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if err := db.Initialize(); err != nil {
		t.Fatalf("Initialize: %v", err)
	}

	var workspaceID, itemTypeID, assetFieldID, requestTypeID, channelID int
	if err := db.QueryRowWrite(`INSERT INTO workspaces (name, key) VALUES ('Asset requests', 'ASTREQ') RETURNING id`).Scan(&workspaceID); err != nil {
		t.Fatalf("insert workspace: %v", err)
	}
	if err := db.QueryRowWrite(`INSERT INTO item_types (name) VALUES ('Asset request type') RETURNING id`).Scan(&itemTypeID); err != nil {
		t.Fatalf("insert item type: %v", err)
	}
	if err := db.QueryRowWrite(`
		INSERT INTO custom_field_definitions (name, field_type, options)
		VALUES ('asset-field', 'asset', '{"asset_set_id":1}')
		RETURNING id
	`).Scan(&assetFieldID); err != nil {
		t.Fatalf("insert asset custom field: %v", err)
	}

	workspaceKey := "form_workspace_ids"
	if channelType == "portal" {
		workspaceKey = "portal_workspace_ids"
	}
	config := fmt.Sprintf(`{"%s":[%d]}`, workspaceKey, workspaceID)
	if err := db.QueryRowWrite(`
		INSERT INTO channels (name, type, direction, status, config)
		VALUES (?, ?, 'inbound', 'enabled', ?) RETURNING id
	`, channelType+" asset channel", channelType, config).Scan(&channelID); err != nil {
		t.Fatalf("insert channel: %v", err)
	}

	var configSetID, screenID int
	if err := db.QueryRowWrite(`INSERT INTO configuration_sets (name) VALUES ('Asset config') RETURNING id`).Scan(&configSetID); err != nil {
		t.Fatalf("insert configuration set: %v", err)
	}
	if err := db.QueryRowWrite(`INSERT INTO screens (name) VALUES ('Asset screen') RETURNING id`).Scan(&screenID); err != nil {
		t.Fatalf("insert screen: %v", err)
	}
	if _, err := db.ExecWrite(`INSERT INTO workspace_configuration_sets (workspace_id, configuration_set_id) VALUES (?, ?)`, workspaceID, configSetID); err != nil {
		t.Fatalf("bind workspace configuration: %v", err)
	}
	if _, err := db.ExecWrite(`INSERT INTO configuration_set_item_types (configuration_set_id, item_type_id, create_screen_id) VALUES (?, ?, ?)`, configSetID, itemTypeID, screenID); err != nil {
		t.Fatalf("bind item type screen: %v", err)
	}
	if _, err := db.ExecWrite(`INSERT INTO screen_fields (screen_id, field_type, field_identifier) VALUES (?, 'custom', ?)`, screenID, strconv.Itoa(assetFieldID)); err != nil {
		t.Fatalf("insert screen field: %v", err)
	}
	if err := db.QueryRowWrite(`
		INSERT INTO request_types (channel_id, name, item_type_id, workspace_id, is_active)
		VALUES (?, 'Asset request', ?, ?, true) RETURNING id
	`, channelID, itemTypeID, workspaceID).Scan(&requestTypeID); err != nil {
		t.Fatalf("insert request type: %v", err)
	}
	if _, err := db.ExecWrite(`
		INSERT INTO request_type_fields (request_type_id, field_identifier, field_type, is_required, display_order)
		VALUES (?, ?, 'custom', false, 1)
	`, requestTypeID, strconv.Itoa(assetFieldID)); err != nil {
		t.Fatalf("insert request type field: %v", err)
	}

	return db, requestTypeID, assetFieldID
}

// Portal channels can bind asset custom fields because the portal resolves
// them through its own asset endpoints.
func TestAllowedCreateScreenCustomFieldIdentifiersAllowsAssetsForPortal(t *testing.T) {
	db, _, assetFieldID := newAssetFieldFixture(t, "portal")

	var workspaceID, itemTypeID int
	if err := db.QueryRow(`
		SELECT rt.workspace_id, rt.item_type_id FROM request_types rt LIMIT 1
	`).Scan(&workspaceID, &itemTypeID); err != nil {
		t.Fatalf("load request type routing: %v", err)
	}

	allowed, err := AllowedCreateScreenCustomFieldIdentifiers(db, workspaceID, itemTypeID, true, false)
	if err != nil {
		t.Fatalf("AllowedCreateScreenCustomFieldIdentifiers(portal): %v", err)
	}
	if _, ok := allowed[strconv.Itoa(assetFieldID)]; !ok {
		t.Fatalf("portal allowlist %v is missing asset field %d", allowed, assetFieldID)
	}
}

// Public form channels cannot resolve asset options, so the asset field stays
// out of their allowlist even when it is on the create screen.
func TestAllowedCreateScreenCustomFieldIdentifiersRejectsAssetsForForms(t *testing.T) {
	db, _, assetFieldID := newAssetFieldFixture(t, "form")

	var workspaceID, itemTypeID int
	if err := db.QueryRow(`
		SELECT rt.workspace_id, rt.item_type_id FROM request_types rt LIMIT 1
	`).Scan(&workspaceID, &itemTypeID); err != nil {
		t.Fatalf("load request type routing: %v", err)
	}

	allowed, err := AllowedCreateScreenCustomFieldIdentifiers(db, workspaceID, itemTypeID, false, false)
	if err != nil {
		t.Fatalf("AllowedCreateScreenCustomFieldIdentifiers(form): %v", err)
	}
	if _, ok := allowed[strconv.Itoa(assetFieldID)]; ok {
		t.Fatalf("form allowlist %v unexpectedly includes asset field %d", allowed, assetFieldID)
	}
}

// Asset report forms exclude multi-asset fields because their list values are
// not expressible in report CQL substitution, while request types keep them.
func TestAllowedCreateScreenCustomFieldIdentifiersExcludesMultiAssetForReports(t *testing.T) {
	db, _, assetFieldID := newAssetFieldFixture(t, "portal")

	var workspaceID, itemTypeID, screenID int
	if err := db.QueryRow(`
		SELECT rt.workspace_id, rt.item_type_id, csit.create_screen_id
		FROM request_types rt
		JOIN workspace_configuration_sets wcs ON wcs.workspace_id = rt.workspace_id
		JOIN configuration_set_item_types csit
		  ON csit.configuration_set_id = wcs.configuration_set_id AND csit.item_type_id = rt.item_type_id
		LIMIT 1
	`).Scan(&workspaceID, &itemTypeID, &screenID); err != nil {
		t.Fatalf("load screen routing: %v", err)
	}
	var multiFieldID int
	if err := db.QueryRowWrite(`
		INSERT INTO custom_field_definitions (name, field_type, options)
		VALUES ('multi-asset-field', 'asset', '{"asset_set_id":1,"multi":true}')
		RETURNING id
	`).Scan(&multiFieldID); err != nil {
		t.Fatalf("insert multi-asset field: %v", err)
	}
	if _, err := db.ExecWrite(`INSERT INTO screen_fields (screen_id, field_type, field_identifier) VALUES (?, 'custom', ?)`, screenID, strconv.Itoa(multiFieldID)); err != nil {
		t.Fatalf("insert screen field: %v", err)
	}

	withMulti, err := AllowedCreateScreenCustomFieldIdentifiers(db, workspaceID, itemTypeID, true, false)
	if err != nil {
		t.Fatalf("AllowedCreateScreenCustomFieldIdentifiers(keep multi): %v", err)
	}
	if _, ok := withMulti[strconv.Itoa(multiFieldID)]; !ok {
		t.Fatalf("multi-asset field missing from the unfiltered allowlist: %v", withMulti)
	}

	withoutMulti, err := AllowedCreateScreenCustomFieldIdentifiers(db, workspaceID, itemTypeID, true, true)
	if err != nil {
		t.Fatalf("AllowedCreateScreenCustomFieldIdentifiers(report): %v", err)
	}
	if _, ok := withoutMulti[strconv.Itoa(multiFieldID)]; ok {
		t.Fatalf("multi-asset field should be excluded for report forms: %v", withoutMulti)
	}
	if _, ok := withoutMulti[strconv.Itoa(assetFieldID)]; !ok {
		t.Fatalf("single asset field should remain allowed for report forms: %v", withoutMulti)
	}
}

// The portal request-type submission validator keeps the submitted asset value
// when the field is bound to a portal channel.
func TestValidateAndSeparateRequestFieldsKeepsPortalAssetValue(t *testing.T) {
	db, requestTypeID, assetFieldID := newAssetFieldFixture(t, "portal")

	value := map[string]any{"id": float64(7), "title": "Bearing", "asset_tag": "AST-7"}
	result, err := ValidateAndSeparateRequestFields(context.Background(), db, &requestTypeID, "Title", "", map[string]any{
		strconv.Itoa(assetFieldID): value,
	})
	if err != nil {
		t.Fatalf("ValidateAndSeparateRequestFields(portal asset): %v", err)
	}
	if got := result.CustomFieldValues[strconv.Itoa(assetFieldID)]; got == nil {
		t.Fatalf("portal asset value was dropped: %#v", result.CustomFieldValues)
	}
}

// A form channel silently drops the same value because the field is not on its
// fillable allowlist.
func TestValidateAndSeparateRequestFieldsDropsFormAssetValue(t *testing.T) {
	db, requestTypeID, assetFieldID := newAssetFieldFixture(t, "form")

	result, err := ValidateAndSeparateRequestFields(context.Background(), db, &requestTypeID, "Title", "", map[string]any{
		strconv.Itoa(assetFieldID): map[string]any{"id": float64(7), "title": "Bearing"},
	})
	if err != nil {
		t.Fatalf("ValidateAndSeparateRequestFields(form asset): %v", err)
	}
	if got := result.CustomFieldValues[strconv.Itoa(assetFieldID)]; got != nil {
		t.Fatalf("form asset value unexpectedly kept: %#v", got)
	}
}
