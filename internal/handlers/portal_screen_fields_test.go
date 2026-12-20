//go:build test

package handlers

import (
	"slices"
	"strconv"
	"testing"

	"windshift/internal/repository"
	"windshift/internal/services"
	"windshift/internal/testutils"
)

func TestPortalFieldsFollowEffectiveCreateScreen(t *testing.T) {
	t.Parallel()
	f := newPortalVisibilityDraftFixture(t)
	db := f.db
	exec := func(query string, args ...any) {
		t.Helper()
		if _, err := db.ExecWrite(query, args...); err != nil {
			t.Fatal(err)
		}
	}
	var workspace, itemType, screen int
	if err := db.QueryRow(`SELECT workspace_id, item_type_id FROM request_types WHERE id = ?`, f.visibleRequestTypeID).Scan(&workspace, &itemType); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(`
		SELECT css.screen_id FROM configuration_set_screens css
		JOIN configuration_sets cs ON cs.id = css.configuration_set_id
		WHERE cs.is_default = true AND css.context = 'create'`).Scan(&screen); err != nil {
		t.Fatal(err)
	}
	addField := func(name string) int {
		t.Helper()
		id := testutils.InsertID(t, db, `INSERT INTO custom_field_definitions (name, field_type) VALUES (?, 'text')`, name)
		exec(`INSERT INTO screen_fields (screen_id, field_type, field_identifier) VALUES (?, 'custom', ?)`, screen, strconv.Itoa(id))
		return id
	}
	requestField := addField("Customer reference")
	exec(`INSERT INTO request_type_fields (request_type_id, field_identifier, field_type, display_order)
		VALUES (?, ?, 'custom', 1)`, f.visibleRequestTypeID, strconv.Itoa(requestField))
	set := testutils.InsertID(t, db, `INSERT INTO asset_management_sets (name) VALUES ('Inventory')`)
	exec(`INSERT INTO asset_set_portal_access (set_id) VALUES (?)`, set)
	report := testutils.InsertID(t, db, `
		INSERT INTO asset_reports (channel_id, asset_set_id, name, run_mode, item_type_id, workspace_id)
		VALUES (?, ?, 'Lookup', 'form', ?, ?)`, f.channelID, set, itemType, workspace)
	reportField := addField("Inventory reference")
	exec(`INSERT INTO asset_report_fields (asset_report_id, field_identifier, field_type, display_order)
		VALUES (?, ?, 'custom', 1)`, report, strconv.Itoa(reportField))

	portal := services.NewPortalService(db)
	checkFields := func(stage string, want ...int) {
		t.Helper()
		fields, err := portal.GetCustomFieldsForChannel(t.Context(), f.channelID, nil, nil, false)
		if err != nil {
			t.Fatal(err)
		}
		var got []int
		for _, field := range fields {
			got = append(got, field.ID)
		}
		if !slices.Equal(got, want) {
			t.Errorf("%s: portal fields = %v, want %v", stage, got, want)
		}
		available, err := availableCreateFields(repository.NewScreenRepository(db), &workspace, itemType, true, false)
		if err != nil {
			t.Fatal(err)
		}
		var ids []string
		for _, field := range available {
			ids = append(ids, field.Identifier)
		}
		expected := []string{"title", "description"}
		for _, id := range want {
			expected = append(expected, strconv.Itoa(id))
		}
		if !slices.Equal(ids, expected) {
			t.Errorf("%s: form builder fields = %v, want %v", stage, ids, expected)
		}
	}
	checkFields("default configuration", requestField, reportField)

	restricted := testutils.InsertID(t, db, `INSERT INTO configuration_sets (name) VALUES ('Other types only')`)
	other := testutils.InsertID(t, db, `INSERT INTO item_types (name) VALUES ('Other type')`)
	exec(`INSERT INTO configuration_set_screens (configuration_set_id, screen_id, context) VALUES (?, ?, 'create')`, restricted, screen)
	exec(`INSERT INTO workspace_configuration_sets (workspace_id, configuration_set_id) VALUES (?, ?)`, workspace, restricted)
	checkFields("empty item type catalog", requestField, reportField)
	exec(`INSERT INTO configuration_set_item_types (configuration_set_id, item_type_id) VALUES (?, ?)`, restricted, other)
	checkFields("excluded item type")
	exec(`INSERT INTO configuration_set_item_types (configuration_set_id, item_type_id) VALUES (?, ?)`, restricted, itemType)
	checkFields("reinstated item type", requestField, reportField)
}
