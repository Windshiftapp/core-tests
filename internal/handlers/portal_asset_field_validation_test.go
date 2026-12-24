//go:build test

package handlers

import (
	"context"
	"fmt"
	"strconv"
	"testing"

	"windshift/internal/testutils"
)

// TestValidatePortalAssetCustomFieldsDeniesUnavailableAssets covers the
// authorization gate that keeps portal submissions from binding an asset
// outside the field's configured set, a set the administrator has not exposed
// to portals, or an asset the field's own query excludes.
func TestValidatePortalAssetCustomFieldsDeniesUnavailableAssets(t *testing.T) {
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

	assetTypeBySet := map[int]int{}
	newAsset := func(setID int, tag string) int {
		t.Helper()
		assetTypeID, ok := assetTypeBySet[setID]
		if !ok {
			assetTypeID = insertID("asset type", `INSERT INTO asset_types (set_id, name) VALUES (?, 'Device') RETURNING id`, setID)
			assetTypeBySet[setID] = assetTypeID
		}
		return insertID("asset", `
			INSERT INTO assets (set_id, asset_type_id, title, asset_tag)
			VALUES (?, ?, ?, ?) RETURNING id
		`, setID, assetTypeID, "Asset "+tag, tag)
	}
	exposeSet := func(setID int) {
		t.Helper()
		if _, err := db.ExecWrite(`INSERT INTO asset_set_portal_access (set_id) VALUES (?)`, setID); err != nil {
			t.Fatalf("grant portal access to set %d: %v", setID, err)
		}
	}

	// Set A is the field's configured set and is exposed to portals. The
	// field's query admits only the MATCH asset.
	setA := insertID("asset set A", `INSERT INTO asset_management_sets (name) VALUES ('Configured set') RETURNING id`)
	exposeSet(setA)
	matchingAssetID := newAsset(setA, "MATCH")
	filteredAssetID := newAsset(setA, "FILTERED")
	// Set B is portal-exposed but is a different set than the field allows.
	setB := insertID("asset set B", `INSERT INTO asset_management_sets (name) VALUES ('Other set') RETURNING id`)
	exposeSet(setB)
	otherSetAssetID := newAsset(setB, "OTHER")
	// Set C has no portal grant, so its assets are never portal-resolvable.
	setC := insertID("asset set C", `INSERT INTO asset_management_sets (name) VALUES ('Unexposed set') RETURNING id`)
	unexposedAssetID := newAsset(setC, "UNEXPOSED")

	fieldID := insertID("asset field", `
		INSERT INTO custom_field_definitions (name, field_type, options)
		VALUES ('Asset field', 'asset', ?) RETURNING id
	`, fmt.Sprintf(`{"asset_set_id":%d,"ql_query":"asset_tag = \"MATCH\""}`, setA))
	fieldKey := strconv.Itoa(fieldID)

	unconfiguredFieldID := insertID("unconfigured asset field", `
		INSERT INTO custom_field_definitions (name, field_type, options)
		VALUES ('Broken asset field', 'asset', '{}') RETURNING id
	`)

	handler := &PortalHandler{db: db}

	tests := []struct {
		name    string
		field   string
		value   any
		wantErr bool
	}{
		{name: "asset matching the configured query", field: fieldKey, value: map[string]any{"id": matchingAssetID}, wantErr: false},
		{name: "same-set asset excluded by the query", field: fieldKey, value: map[string]any{"id": filteredAssetID}, wantErr: true},
		{name: "asset in another set", field: fieldKey, value: map[string]any{"id": otherSetAssetID}, wantErr: true},
		{name: "asset in a set without a portal grant", field: fieldKey, value: map[string]any{"id": unexposedAssetID}, wantErr: true},
		{name: "missing asset", field: fieldKey, value: map[string]any{"id": 999999}, wantErr: true},
		{name: "malformed value", field: fieldKey, value: "not-an-id", wantErr: true},
		{name: "array with a malformed entry", field: fieldKey, value: []any{float64(matchingAssetID), "nope"}, wantErr: true},
		{name: "asset field without a configured set", field: strconv.Itoa(unconfiguredFieldID), value: map[string]any{"id": matchingAssetID}, wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := handler.validatePortalAssetCustomFields(
				context.Background(), nil, nil,
				map[string]any{tt.field: tt.value},
			)
			if tt.wantErr && err == nil {
				t.Fatal("expected the asset value to be rejected")
			}
			if !tt.wantErr && err != nil {
				t.Fatalf("expected the asset value to be accepted, got %v", err)
			}
		})
	}
}
