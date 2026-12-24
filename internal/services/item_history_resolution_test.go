//go:build test

package services_test

import (
	"encoding/json"
	"fmt"
	"testing"

	"windshift/internal/repository"
	"windshift/internal/services"
	"windshift/internal/testutils"
)

func newTestItemApplication(t *testing.T, tdb *testutils.TestDB) *services.ItemApplicationService {
	t.Helper()
	permissions, err := services.NewPermissionService(tdb.GetDatabase(), services.DefaultPermissionCacheConfig())
	if err != nil {
		t.Fatalf("create permission service: %v", err)
	}
	t.Cleanup(func() { _ = permissions.Close() })
	creation := services.NewItemCreationService(tdb.GetDatabase(), permissions)
	update := services.NewItemUpdateApplicationService(tdb.GetDatabase(), permissions)
	deletion := services.NewItemDeletionApplicationService(tdb.GetDatabase(), permissions)
	return services.NewItemApplicationService(tdb.GetDatabase(), permissions, creation, update, deletion).
		WithAssetPermissions(services.NewAssetPermissionService(repository.NewAssetRepository(tdb.GetDatabase()), permissions))
}

type historyValue struct {
	FieldName string
	OldValue  string
	NewValue  string
}

func historyValues(t *testing.T, application *services.ItemApplicationService, userID, itemID int) map[string]historyValue {
	t.Helper()
	history, err := application.History(t.Context(), userID, itemID)
	if err != nil {
		t.Fatalf("load history: %v", err)
	}
	values := map[string]historyValue{}
	for _, entry := range history {
		value := historyValue{}
		if entry.ResolvedFieldName != nil {
			value.FieldName = *entry.ResolvedFieldName
		}
		if entry.ResolvedOldValue != nil {
			value.OldValue = *entry.ResolvedOldValue
		}
		if entry.ResolvedNewValue != nil {
			value.NewValue = *entry.ResolvedNewValue
		}
		values[entry.FieldName] = value
	}
	return values
}

func insertItemHistory(t *testing.T, tdb *testutils.TestDB, itemID, userID int, field, oldValue, newValue string) {
	t.Helper()
	var old any
	if oldValue != "" {
		old = oldValue
	}
	testutils.InsertID(t, tdb.GetDatabase(), `
		INSERT INTO item_history (item_id, user_id, field_name, old_value, new_value)
		VALUES (?, ?, ?, ?, ?)
	`, itemID, userID, field, old, newValue)
}

// The History tab renders reference fields from resolved_*_value. Creator and
// workspace are recorded as raw ids on every creation, so the server must
// resolve them in the same history read instead of making the tab fetch names
// separately.
func TestItemHistoryResolvesCreatorAndWorkspaceNames(t *testing.T) {
	tdb := testutils.CreateTestDB(t, true)
	t.Cleanup(func() { _ = tdb.Close() })
	data := tdb.SeedTestData(t)
	application := newTestItemApplication(t, tdb)

	actor := services.AuditActor{UserID: data.UserID, Username: "testuser"}
	created, err := application.Create(t.Context(), actor, services.ItemCreateInput{
		WorkspaceID: data.WorkspaceID,
		Title:       "Resolved history",
	})
	if err != nil {
		t.Fatalf("create item: %v", err)
	}

	resolved := historyValues(t, application, data.UserID, created.ID)
	if got := resolved["creator_id"].NewValue; got != "Test User" {
		t.Errorf("resolved creator_id = %q, want %q", got, "Test User")
	}
	if got := resolved["workspace_id"].NewValue; got != "Test Workspace" {
		t.Errorf("resolved workspace_id = %q, want %q", got, "Test Workspace")
	}
}

// Iteration and time-project assignments are stored as ids and must render as
// their names, like the other reference fields.
func TestItemHistoryResolvesIterationAndTimeProjectNames(t *testing.T) {
	tdb := testutils.CreateTestDB(t, true)
	t.Cleanup(func() { _ = tdb.Close() })
	data := tdb.SeedTestData(t)
	application := newTestItemApplication(t, tdb)

	iterationID := testutils.InsertID(t, tdb.GetDatabase(), `
		INSERT INTO iterations (name, start_date, end_date, status, is_global, workspace_id)
		VALUES ('Sprint 1', '2026-01-01', '2026-01-14', 'planned', false, ?)
	`, data.WorkspaceID)
	projectID := testutils.InsertID(t, tdb.GetDatabase(),
		`INSERT INTO time_projects (name) VALUES ('Billable')`)

	actor := services.AuditActor{UserID: data.UserID, Username: "testuser"}
	created, err := application.Create(t.Context(), actor, services.ItemCreateInput{
		WorkspaceID: data.WorkspaceID,
		Title:       "Planning history",
	})
	if err != nil {
		t.Fatalf("create item: %v", err)
	}
	insertItemHistory(t, tdb, created.ID, data.UserID, "iteration_id", "", fmt.Sprintf("%d", iterationID))
	insertItemHistory(t, tdb, created.ID, data.UserID, "time_project_id", "", fmt.Sprintf("%d", projectID))

	resolved := historyValues(t, application, data.UserID, created.ID)
	if got := resolved["iteration_id"].NewValue; got != "Sprint 1" {
		t.Errorf("resolved iteration_id = %q, want %q", got, "Sprint 1")
	}
	if got := resolved["time_project_id"].NewValue; got != "Billable" {
		t.Errorf("resolved time_project_id = %q, want %q", got, "Billable")
	}
}

// Related work items resolve to their key when the viewer can see them and are
// masked otherwise, so history cannot reveal an inaccessible item's key.
func TestItemHistoryResolvesAndMasksRelatedWorkItem(t *testing.T) {
	tdb := testutils.CreateTestDB(t, true)
	t.Cleanup(func() { _ = tdb.Close() })
	data := tdb.SeedTestData(t)
	application := newTestItemApplication(t, tdb)

	actor := services.AuditActor{UserID: data.UserID, Username: "testuser"}
	visible, err := application.Create(t.Context(), actor, services.ItemCreateInput{
		WorkspaceID: data.WorkspaceID,
		Title:       "Visible related",
	})
	if err != nil {
		t.Fatalf("create visible item: %v", err)
	}

	hiddenWorkspaceID := testutils.InsertID(t, tdb.GetDatabase(),
		`INSERT INTO workspaces (name, key, active) VALUES ('Hidden', 'HID', true)`)
	hiddenItemID := testutils.InsertID(t, tdb.GetDatabase(), `
		INSERT INTO items (workspace_id, workspace_item_number, title, frac_index)
		VALUES (?, 1, 'Hidden related', ?)
	`, hiddenWorkspaceID, testutils.NextTestFracIndex())

	host, err := application.Create(t.Context(), actor, services.ItemCreateInput{
		WorkspaceID: data.WorkspaceID,
		Title:       "History host",
	})
	if err != nil {
		t.Fatalf("create host item: %v", err)
	}
	insertItemHistory(t, tdb, host.ID, data.UserID, "related_work_item_id", "", fmt.Sprintf("%d", visible.ID))
	insertItemHistory(t, tdb, host.ID, data.UserID, "related_work_item_id", "", fmt.Sprintf("%d", hiddenItemID))

	history, err := application.History(t.Context(), data.UserID, host.ID)
	if err != nil {
		t.Fatalf("load history: %v", err)
	}
	resolvedByItem := map[string]*string{}
	for _, entry := range history {
		if entry.FieldName == "related_work_item_id" && entry.NewValue != nil {
			resolvedByItem[*entry.NewValue] = entry.ResolvedNewValue
		}
	}
	if got := resolvedByItem[fmt.Sprintf("%d", visible.ID)]; got == nil || *got != visible.Key {
		t.Errorf("resolved visible related_work_item_id = %v, want %q", got, visible.Key)
	}
	if got := resolvedByItem[fmt.Sprintf("%d", hiddenItemID)]; got != nil {
		t.Errorf("inaccessible related work item %d resolved to %q, want masked", hiddenItemID, *got)
	}
}

// Custom fields are stored under cf_<id>; history must render the configured
// field name and resolve select option ids and user references.
func TestItemHistoryResolvesCustomFieldNameAndValues(t *testing.T) {
	tdb := testutils.CreateTestDB(t, true)
	t.Cleanup(func() { _ = tdb.Close() })
	data := tdb.SeedTestData(t)
	application := newTestItemApplication(t, tdb)

	selectFieldID := testutils.InsertID(t, tdb.GetDatabase(), `
		INSERT INTO custom_field_definitions (name, field_type, options)
		VALUES ('Severity', 'select', '{"next_id":3,"items":[{"id":1,"label":"Low"},{"id":2,"label":"High"}]}')
	`)
	userFieldID := testutils.InsertID(t, tdb.GetDatabase(), `
		INSERT INTO custom_field_definitions (name, field_type) VALUES ('Reviewer', 'user')
	`)
	multiSelectFieldID := testutils.InsertID(t, tdb.GetDatabase(), `
		INSERT INTO custom_field_definitions (name, field_type, options)
		VALUES ('Tags', 'multiselect', '{"next_id":3,"items":[{"id":1,"label":"Low"},{"id":2,"label":"High"}]}')
	`)

	actor := services.AuditActor{UserID: data.UserID, Username: "testuser"}
	created, err := application.Create(t.Context(), actor, services.ItemCreateInput{
		WorkspaceID: data.WorkspaceID,
		Title:       "Custom field history",
	})
	if err != nil {
		t.Fatalf("create item: %v", err)
	}
	if _, err := application.Patch(t.Context(), actor, created.ID, map[string]json.RawMessage{
		"custom_fields": json.RawMessage(fmt.Sprintf(`{"%d": 2, "%d": %d, "%d": [1,2]}`, selectFieldID, userFieldID, data.UserID, multiSelectFieldID)),
	}); err != nil {
		t.Fatalf("patch item: %v", err)
	}

	resolved := historyValues(t, application, data.UserID, created.ID)
	severity := resolved[fmt.Sprintf("cf_%d", selectFieldID)]
	if severity.FieldName != "Severity" {
		t.Errorf("resolved select field name = %q, want %q", severity.FieldName, "Severity")
	}
	if severity.NewValue != "High" {
		t.Errorf("resolved select value = %q, want %q", severity.NewValue, "High")
	}
	reviewer := resolved[fmt.Sprintf("cf_%d", userFieldID)]
	if reviewer.FieldName != "Reviewer" {
		t.Errorf("resolved user field name = %q, want %q", reviewer.FieldName, "Reviewer")
	}
	if reviewer.NewValue != "Test User" {
		t.Errorf("resolved user value = %q, want %q", reviewer.NewValue, "Test User")
	}
	tags := resolved[fmt.Sprintf("cf_%d", multiSelectFieldID)]
	if tags.NewValue != "Low, High" {
		t.Errorf("resolved multiselect value = %q, want %q", tags.NewValue, "Low, High")
	}
}

// fakeAssetPermissions lets the test exercise both sides of the asset-set
// gate without standing up the full asset role tables.
type fakeAssetPermissions struct {
	allowed bool
}

func (f fakeAssetPermissions) HasAssetSetPermission(userID, setID int, permissionKey string) (bool, error) {
	return f.allowed, nil
}

// An asset custom-field reference resolves only when the viewer can see the
// asset's set, so history never leaks an asset title.
func TestItemHistoryResolvesAndMasksAssetCustomField(t *testing.T) {
	tdb := testutils.CreateTestDB(t, true)
	t.Cleanup(func() { _ = tdb.Close() })
	data := tdb.SeedTestData(t)
	application := newTestItemApplication(t, tdb)

	setID := testutils.InsertID(t, tdb.GetDatabase(), `
		INSERT INTO asset_management_sets (name, created_by) VALUES ('Fleet', ?)
	`, data.UserID)
	typeID := testutils.InsertID(t, tdb.GetDatabase(), `
		INSERT INTO asset_types (set_id, name) VALUES (?, 'Laptop')
	`, setID)
	assetID := testutils.InsertID(t, tdb.GetDatabase(), `
		INSERT INTO assets (set_id, asset_type_id, title, asset_tag, created_by)
		VALUES (?, ?, 'Secret laptop', 'SEC-1', ?)
	`, setID, typeID, data.UserID)
	assetFieldID := testutils.InsertID(t, tdb.GetDatabase(), `
		INSERT INTO custom_field_definitions (name, field_type) VALUES ('Related asset', 'asset')
	`)

	actor := services.AuditActor{UserID: data.UserID, Username: "testuser"}
	created, err := application.Create(t.Context(), actor, services.ItemCreateInput{
		WorkspaceID: data.WorkspaceID,
		Title:       "Asset history",
	})
	if err != nil {
		t.Fatalf("create item: %v", err)
	}
	field := fmt.Sprintf("cf_%d", assetFieldID)
	insertItemHistory(t, tdb, created.ID, data.UserID, field, "", fmt.Sprintf("%d", assetID))

	application.WithAssetPermissions(fakeAssetPermissions{allowed: true})
	resolved := historyValues(t, application, data.UserID, created.ID)
	if got := resolved[field].NewValue; got != "SEC-1 - Secret laptop" {
		t.Errorf("visible asset resolved to %q, want %q", got, "SEC-1 - Secret laptop")
	}

	application.WithAssetPermissions(fakeAssetPermissions{allowed: false})
	resolved = historyValues(t, application, data.UserID, created.ID)
	if got := resolved[field].NewValue; got != "" {
		t.Errorf("inaccessible asset resolved to %q, want masked", got)
	}
}

// Virtual request-type fields are keyed by identifier; history must render the
// configured display name and resolve select option values to labels.
func TestItemHistoryResolvesVirtualFieldLabelAndSelectValue(t *testing.T) {
	tdb := testutils.CreateTestDB(t, true)
	t.Cleanup(func() { _ = tdb.Close() })
	data := tdb.SeedTestData(t)
	application := newTestItemApplication(t, tdb)

	var itemTypeID int
	if err := tdb.QueryRow(`SELECT id FROM item_types ORDER BY id LIMIT 1`).Scan(&itemTypeID); err != nil {
		t.Fatalf("load item type: %v", err)
	}
	channelID := testutils.InsertID(t, tdb.GetDatabase(), `
		INSERT INTO channels (name, type, direction, status) VALUES ('Portal', 'portal', 'inbound', 'enabled')
	`)
	requestTypeID := testutils.InsertID(t, tdb.GetDatabase(), `
		INSERT INTO request_types (channel_id, name, item_type_id, workspace_id)
		VALUES (?, 'Support', ?, ?)
	`, channelID, itemTypeID, data.WorkspaceID)
	testutils.InsertID(t, tdb.GetDatabase(), `
		INSERT INTO request_type_fields (request_type_id, field_identifier, field_type, display_name, virtual_field_type, virtual_field_options)
		VALUES (?, 'urgency', 'virtual', 'Urgency', 'select', '[{"value":"p1","label":"Critical"}]')
	`, requestTypeID)

	actor := services.AuditActor{UserID: data.UserID, Username: "testuser"}
	created, err := application.Create(t.Context(), actor, services.ItemCreateInput{
		WorkspaceID: data.WorkspaceID,
		Title:       "Portal request",
	})
	if err != nil {
		t.Fatalf("create item: %v", err)
	}
	insertItemHistory(t, tdb, created.ID, data.UserID, "virtual_urgency", "", "p1")

	resolved := historyValues(t, application, data.UserID, created.ID)
	urgency := resolved["virtual_urgency"]
	if urgency.FieldName != "Urgency" {
		t.Errorf("resolved virtual field name = %q, want %q", urgency.FieldName, "Urgency")
	}
	if urgency.NewValue != "Critical" {
		t.Errorf("resolved virtual select value = %q, want %q", urgency.NewValue, "Critical")
	}
}
