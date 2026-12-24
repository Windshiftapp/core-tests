//go:build test

package handlers

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"windshift/internal/auth"
	"windshift/internal/blobstore"
	"windshift/internal/middleware"
	"windshift/internal/testutils"
)

// TestSearchPortalAssetsByFieldEvaluatesStoredQuery covers the asset custom
// field picker path: the server loads the field's admin-configured set and
// query, checks the set's portal grant, and never trusts caller CQL.
func TestSearchPortalAssetsByFieldEvaluatesStoredQuery(t *testing.T) {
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

	workspaceID := insertID("workspace", `INSERT INTO workspaces (name, key) VALUES ('Asset field search', 'AFS') RETURNING id`)
	itemTypeID := insertID("item type", `INSERT INTO item_types (name) VALUES ('Asset field search type') RETURNING id`)
	configSetID := insertID("configuration set", `INSERT INTO configuration_sets (name) VALUES ('Asset field search config') RETURNING id`)
	screenID := insertID("screen", `INSERT INTO screens (name) VALUES ('Asset field search screen') RETURNING id`)
	channelConfig := fmt.Sprintf(`{"portal_slug":"asset-field-search","portal_workspace_ids":[%d]}`, workspaceID)
	channelID := insertID("channel", `
		INSERT INTO channels (name, type, direction, status, config, public_slug)
		VALUES ('Asset field search portal', 'portal', 'inbound', 'enabled', ?, 'asset-field-search') RETURNING id
	`, channelConfig)
	if _, err := db.ExecWrite(`INSERT INTO workspace_configuration_sets (workspace_id, configuration_set_id) VALUES (?, ?)`, workspaceID, configSetID); err != nil {
		t.Fatalf("bind workspace configuration: %v", err)
	}
	if _, err := db.ExecWrite(`INSERT INTO configuration_set_item_types (configuration_set_id, item_type_id, create_screen_id) VALUES (?, ?, ?)`, configSetID, itemTypeID, screenID); err != nil {
		t.Fatalf("bind item type screen: %v", err)
	}

	setID := insertID("asset set", `INSERT INTO asset_management_sets (name) VALUES ('Searchable set') RETURNING id`)
	assetTypeID := insertID("asset type", `INSERT INTO asset_types (set_id, name) VALUES (?, 'Device') RETURNING id`, setID)
	matchingAssetID := insertID("matching asset", `
		INSERT INTO assets (set_id, asset_type_id, title, asset_tag)
		VALUES (?, ?, 'Matching device', 'MATCH-1') RETURNING id
	`, setID, assetTypeID)
	insertID("other asset", `
		INSERT INTO assets (set_id, asset_type_id, title, asset_tag)
		VALUES (?, ?, 'Other device', 'OTHER-1') RETURNING id
	`, setID, assetTypeID)
	if _, err := db.ExecWrite(`INSERT INTO asset_set_portal_access (set_id) VALUES (?)`, setID); err != nil {
		t.Fatalf("grant portal access: %v", err)
	}

	// One field uses the canonical ql_query key, the other only the legacy
	// cql_query alias.
	fieldIDs := map[string]int{}
	for _, key := range []string{"ql_query", "cql_query"} {
		fieldID := insertID("asset field", `
			INSERT INTO custom_field_definitions (name, field_type, options)
			VALUES (?, 'asset', ?) RETURNING id
		`, "Component "+key, fmt.Sprintf(`{"asset_set_id":%d,"%s":"asset_tag = \"MATCH-1\""}`, setID, key))
		fieldIDs[key] = fieldID
		if _, err := db.ExecWrite(`INSERT INTO screen_fields (screen_id, field_type, field_identifier) VALUES (?, 'custom', ?)`, screenID, fmt.Sprintf("%d", fieldID)); err != nil {
			t.Fatalf("insert screen field: %v", err)
		}
	}
	requestTypeID := insertID("request type", `
		INSERT INTO request_types (channel_id, name, item_type_id, workspace_id, is_active)
		VALUES (?, 'Bug report', ?, ?, true) RETURNING id
	`, channelID, itemTypeID, workspaceID)
	for _, fieldID := range fieldIDs {
		if _, err := db.ExecWrite(`
			INSERT INTO request_type_fields (request_type_id, field_identifier, field_type, is_required, display_order)
			VALUES (?, ?, 'custom', false, 1)
		`, requestTypeID, fmt.Sprintf("%d", fieldID)); err != nil {
			t.Fatalf("insert request type field: %v", err)
		}
	}

	sessionManager := auth.NewSessionManagerWithValidationCacheTTL(db, false, false, nil, "asset-field-search-secret", "strict", auth.DefaultSessionValidationCacheTTL)
	handler := NewPortalHandler(db, sessionManager, nil, nil, blobstore.Disabled())

	search := func(fieldID int) []map[string]any {
		t.Helper()
		request := httptest.NewRequest(
			http.MethodGet,
			fmt.Sprintf("/api/portal/asset-field-search/assets/search?field_id=%d", fieldID),
			nil,
		)
		request.SetPathValue("slug", "asset-field-search")
		request = request.WithContext(context.WithValue(request.Context(), middleware.ContextKeySession, &auth.Session{UserID: 1}))
		recorder := httptest.NewRecorder()
		handler.SearchPortalAssets(recorder, request)

		if recorder.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200; body=%s", recorder.Code, recorder.Body.String())
		}
		var response struct {
			Assets []map[string]any `json:"assets"`
		}
		if err := json.NewDecoder(recorder.Body).Decode(&response); err != nil {
			t.Fatalf("decode response: %v", err)
		}
		return response.Assets
	}

	for _, key := range []string{"ql_query", "cql_query"} {
		t.Run(key, func(t *testing.T) {
			assets := search(fieldIDs[key])
			if len(assets) != 1 {
				t.Fatalf("assets = %+v, want only the asset matching the stored %s", assets, key)
			}
			if got := int(assets[0]["id"].(float64)); got != matchingAssetID {
				t.Fatalf("asset id = %d, want %d", got, matchingAssetID)
			}
		})
	}

	// Revoking the set's portal grant must hide the field's options.
	if _, err := db.ExecWrite(`DELETE FROM asset_set_portal_access WHERE set_id = ?`, setID); err != nil {
		t.Fatalf("revoke portal access: %v", err)
	}
	if assets := search(fieldIDs["ql_query"]); len(assets) != 0 {
		t.Fatalf("assets = %+v, want none after the portal grant is revoked", assets)
	}
}
