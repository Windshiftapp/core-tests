//go:build test

package handlers

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"

	"windshift/internal/auth"
	"windshift/internal/blobstore"
	"windshift/internal/middleware"
	"windshift/internal/testutils"
)

// assetReportFieldFixture builds a portal with a form-mode asset report, one
// bound single-asset custom field, and a second unbound asset field whose id
// can collide with a virtual field identifier.
type assetReportFieldFixture struct {
	handler           *PortalHandler
	reportID          int
	fieldID           int
	otherAssetFieldID int
	matchingAssetID   int
	filteredAssetID   int
}

func newAssetReportFieldFixture(t *testing.T) *assetReportFieldFixture {
	t.Helper()
	tdb := testutils.CreateTestDB(t, true)
	t.Cleanup(func() { tdb.Close() })
	db := tdb.GetDatabase()

	insertID := func(label, query string, args ...interface{}) int {
		t.Helper()
		var id int
		if err := db.QueryRowWrite(query, args...).Scan(&id); err != nil {
			t.Fatalf("insert %s: %v", label, err)
		}
		return id
	}

	workspaceID := insertID("workspace", `INSERT INTO workspaces (name, key) VALUES ('Report field params', 'RFP') RETURNING id`)
	itemTypeID := insertID("item type", `INSERT INTO item_types (name) VALUES ('Report field param type') RETURNING id`)
	configSetID := insertID("configuration set", `INSERT INTO configuration_sets (name) VALUES ('Report field param config') RETURNING id`)
	screenID := insertID("screen", `INSERT INTO screens (name) VALUES ('Report field param screen') RETURNING id`)
	channelConfig := fmt.Sprintf(`{"portal_slug":"report-field-params","portal_workspace_ids":[%d]}`, workspaceID)
	channelID := insertID("channel", `
		INSERT INTO channels (name, type, direction, status, config, public_slug)
		VALUES ('Report field params portal', 'portal', 'inbound', 'enabled', ?, 'report-field-params') RETURNING id
	`, channelConfig)
	if _, err := db.ExecWrite(`INSERT INTO workspace_configuration_sets (workspace_id, configuration_set_id) VALUES (?, ?)`, workspaceID, configSetID); err != nil {
		t.Fatalf("bind workspace configuration: %v", err)
	}
	if _, err := db.ExecWrite(`INSERT INTO configuration_set_item_types (configuration_set_id, item_type_id, create_screen_id) VALUES (?, ?, ?)`, configSetID, itemTypeID, screenID); err != nil {
		t.Fatalf("bind item type screen: %v", err)
	}

	setID := insertID("asset set", `INSERT INTO asset_management_sets (name) VALUES ('Report field set') RETURNING id`)
	if _, err := db.ExecWrite(`INSERT INTO asset_set_portal_access (set_id) VALUES (?)`, setID); err != nil {
		t.Fatalf("grant portal access: %v", err)
	}
	assetTypeID := insertID("asset type", `INSERT INTO asset_types (set_id, name) VALUES (?, 'Device') RETURNING id`, setID)
	matchingAssetID := insertID("matching asset", `
		INSERT INTO assets (set_id, asset_type_id, title, asset_tag)
		VALUES (?, ?, 'Matching device', 'MATCH') RETURNING id
	`, setID, assetTypeID)
	filteredAssetID := insertID("filtered asset", `
		INSERT INTO assets (set_id, asset_type_id, title, asset_tag)
		VALUES (?, ?, 'Filtered device', 'FILTERED') RETURNING id
	`, setID, assetTypeID)

	fieldID := insertID("asset field", `
		INSERT INTO custom_field_definitions (name, field_type, options)
		VALUES ('Component', 'asset', ?) RETURNING id
	`, fmt.Sprintf(`{"asset_set_id":%d,"ql_query":"asset_tag = \"MATCH\""}`, setID))
	if _, err := db.ExecWrite(`INSERT INTO screen_fields (screen_id, field_type, field_identifier) VALUES (?, 'custom', ?)`, screenID, strconv.Itoa(fieldID)); err != nil {
		t.Fatalf("insert screen field: %v", err)
	}
	// Not bound to the report; only exists so a virtual field can reuse its id.
	otherAssetFieldID := insertID("unbound asset field", `
		INSERT INTO custom_field_definitions (name, field_type, options)
		VALUES ('Other component', 'asset', ?) RETURNING id
	`, fmt.Sprintf(`{"asset_set_id":%d}`, setID))

	reportID := insertID("asset report", `
		INSERT INTO asset_reports
			(channel_id, asset_set_id, name, is_active, column_config, run_mode, item_type_id, workspace_id)
		VALUES (?, ?, 'Filtered report', true, '["title","asset_tag"]', 'form', ?, ?) RETURNING id
	`, channelID, setID, itemTypeID, workspaceID)
	if _, err := db.ExecWrite(`
		INSERT INTO asset_report_fields (asset_report_id, field_identifier, field_type, is_required, display_order)
		VALUES (?, ?, 'custom', false, 1)
	`, reportID, strconv.Itoa(fieldID)); err != nil {
		t.Fatalf("insert report field: %v", err)
	}
	// Virtual field whose identifier collides with the unbound asset field id.
	if _, err := db.ExecWrite(`
		INSERT INTO asset_report_fields (asset_report_id, field_identifier, field_type, virtual_field_type, is_required, display_order)
		VALUES (?, ?, 'virtual', 'text', false, 2)
	`, reportID, strconv.Itoa(otherAssetFieldID)); err != nil {
		t.Fatalf("insert virtual report field: %v", err)
	}

	sessionManager := auth.NewSessionManagerWithValidationCacheTTL(db, false, false, nil, "report-field-params-secret", "strict", auth.DefaultSessionValidationCacheTTL)
	return &assetReportFieldFixture{
		handler:           NewPortalHandler(db, sessionManager, nil, nil, blobstore.Disabled()),
		reportID:          reportID,
		fieldID:           fieldID,
		otherAssetFieldID: otherAssetFieldID,
		matchingAssetID:   matchingAssetID,
		filteredAssetID:   filteredAssetID,
	}
}

func (f *assetReportFieldFixture) execute(t *testing.T, body string) int {
	t.Helper()
	request := httptest.NewRequest(
		http.MethodPost,
		fmt.Sprintf("/api/portal/report-field-params/asset-reports/%d/execute", f.reportID),
		bytes.NewBufferString(body),
	)
	request.Header.Set("Content-Type", "application/json")
	request.SetPathValue("slug", "report-field-params")
	request.SetPathValue("id", strconv.Itoa(f.reportID))
	request = request.WithContext(context.WithValue(request.Context(), middleware.ContextKeySession, &auth.Session{UserID: 1}))
	recorder := httptest.NewRecorder()
	f.handler.ExecuteAssetReport(recorder, request)
	return recorder.Code
}

// TestExecuteAssetReportValidatesAssetFieldParams covers form-mode reports:
// an asset parameter must satisfy the field's set grant and configured query,
// not just be a permitted parameter name.
func TestExecuteAssetReportValidatesAssetFieldParams(t *testing.T) {
	fixture := newAssetReportFieldFixture(t)

	if status := fixture.execute(t, fmt.Sprintf(`{"params":{"%d":%d}}`, fixture.fieldID, fixture.filteredAssetID)); status != http.StatusBadRequest {
		t.Fatalf("filtered asset param status = %d, want 400", status)
	}
	if status := fixture.execute(t, fmt.Sprintf(`{"params":{"%d":%d}}`, fixture.fieldID, fixture.matchingAssetID)); status != http.StatusOK {
		t.Fatalf("matching asset param status = %d, want 200", status)
	}
}

// TestExecuteAssetReportIgnoresVirtualNumericIdentifiers covers the schema
// filter: a virtual field whose identifier happens to match an unrelated asset
// custom-field id must not be validated as an asset reference.
func TestExecuteAssetReportIgnoresVirtualNumericIdentifiers(t *testing.T) {
	fixture := newAssetReportFieldFixture(t)

	body := fmt.Sprintf(`{"params":{"%d":"anything"}}`, fixture.otherAssetFieldID)
	if status := fixture.execute(t, body); status != http.StatusOK {
		t.Fatalf("virtual numeric identifier status = %d, want 200", status)
	}
}
