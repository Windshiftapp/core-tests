//go:build test

package handlers

import (
	"encoding/json"
	"fmt"
	"net/http"
	"testing"

	"windshift/internal/models"
	"windshift/internal/repository"
	"windshift/internal/testutils"
)

func newRequestTypeValidationFixture(t *testing.T) (*RequestTypeHandler, int, int) {
	t.Helper()

	tdb := testutils.CreateTestDB(t, true)
	t.Cleanup(func() { _ = tdb.Close() })
	db := tdb.GetDatabase()

	var itemTypeID int
	if err := db.QueryRow(`SELECT id FROM item_types LIMIT 1`).Scan(&itemTypeID); err != nil {
		t.Fatalf("find seeded item type: %v", err)
	}

	var channelID int
	if err := db.QueryRowWrite(`
		INSERT INTO channels (name, type, direction, status)
		VALUES ('Request type validation channel', 'portal', 'inbound', 'enabled')
		RETURNING id
	`).Scan(&channelID); err != nil {
		t.Fatalf("create validation channel: %v", err)
	}

	var workspaceID int
	if err := db.QueryRowWrite(`
		INSERT INTO workspaces (name, key) VALUES ('Validation workspace', 'VALW') RETURNING id
	`).Scan(&workspaceID); err != nil {
		t.Fatalf("create validation workspace: %v", err)
	}

	var requestTypeID int
	if err := db.QueryRowWrite(`
		INSERT INTO request_types (channel_id, name, item_type_id, workspace_id, config)
		VALUES (?, 'Existing request type', ?, ?, '{}')
		RETURNING id
	`, channelID, itemTypeID, workspaceID).Scan(&requestTypeID); err != nil {
		t.Fatalf("create existing request type: %v", err)
	}

	handler := NewRequestTypeHandler(
		repository.NewRequestTypeRepository(db),
		nil,
		nil,
		repository.NewItemTypeRepository(db),
		nil,
		nil,
	)
	return handler, channelID, requestTypeID
}

func TestRequestTypeHandler_CreateAndUpdate_ValidateSharedBasics(t *testing.T) {
	handler, channelID, requestTypeID := newRequestTypeValidationFixture(t)

	tests := []struct {
		name     string
		handle   testutils.TestHandler
		method   string
		path     string
		body     string
		expected string
	}{
		{
			name:     "create requires name",
			handle:   handler.Create,
			method:   http.MethodPost,
			path:     fmt.Sprintf("/api/channels/%d/request-types", channelID),
			body:     `{"item_type_id":1}`,
			expected: "Request type name is required",
		},
		{
			name:     "create requires item type",
			handle:   handler.Create,
			method:   http.MethodPost,
			path:     fmt.Sprintf("/api/channels/%d/request-types", channelID),
			body:     `{"name":"Support"}`,
			expected: "Item type ID is required",
		},
		{
			name:     "create rejects unknown item type",
			handle:   handler.Create,
			method:   http.MethodPost,
			path:     fmt.Sprintf("/api/channels/%d/request-types", channelID),
			body:     `{"name":"Support","item_type_id":999999999}`,
			expected: "Item type not found",
		},
		{
			name:     "update requires name",
			handle:   handler.Update,
			method:   http.MethodPut,
			path:     fmt.Sprintf("/api/channels/%d/request-types/%d", channelID, requestTypeID),
			body:     `{"name":"","item_type_id":1}`,
			expected: "Request type name is required",
		},
		{
			name:     "update rejects an item type change",
			handle:   handler.Update,
			method:   http.MethodPut,
			path:     fmt.Sprintf("/api/channels/%d/request-types/%d", channelID, requestTypeID),
			body:     `{"name":"Updated support","item_type_id":999999999}`,
			expected: "Request type item type cannot be changed after creation",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := testutils.CreateJSONRequest(t, tt.method, tt.path, json.RawMessage(tt.body))
			req.SetPathValue("channel_id", testutils.IntToString(channelID))
			req.SetPathValue("id", testutils.IntToString(requestTypeID))

			rr := testutils.ExecuteAuthenticatedRequest(t, tt.handle, req, nil)
			testutils.AssertValidationError(t, rr, tt.expected)
		})
	}
}

// validateRequestTypeTitleSource is the invariant the fields endpoint applies
// before persisting a schema: a form must always be able to produce an item
// title, either from a visible title field or a non-empty title template.
func TestValidateRequestTypeTitleSource(t *testing.T) {
	titleVisible := []models.RequestTypeField{{FieldIdentifier: "title", FieldType: "default"}}
	titleHidden := []models.RequestTypeField{{FieldIdentifier: "title", FieldType: "default", IsHidden: true}}
	noTitle := []models.RequestTypeField{{FieldIdentifier: "description", FieldType: "default"}}

	tests := []struct {
		name    string
		rt      *models.RequestType
		fields  []models.RequestTypeField
		wantErr bool
	}{
		{name: "visible title field", rt: &models.RequestType{}, fields: titleVisible},
		{name: "hidden title with template", rt: &models.RequestType{TitleTemplate: "Request"}, fields: titleHidden},
		{name: "no title field with template", rt: &models.RequestType{TitleTemplate: "Request"}, fields: noTitle},
		{name: "hidden title without template", rt: &models.RequestType{}, fields: titleHidden, wantErr: true},
		{name: "no title field without template", rt: &models.RequestType{}, fields: noTitle, wantErr: true},
		{name: "email intake is exempt", rt: &models.RequestType{Kind: models.RequestTypeKindEmail}, fields: nil},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := validateRequestTypeTitleSource(tt.rt, tt.fields)
			if (err != nil) != tt.wantErr {
				t.Fatalf("validateRequestTypeTitleSource() error = %v, wantErr %v", err, tt.wantErr)
			}
		})
	}
}

// The fields endpoint must reject a schema that leaves the form with no way to
// produce a title, before it touches the create screen or persists anything.
func TestRequestTypeHandler_UpdateFieldsRejectsMissingTitleSource(t *testing.T) {
	handler, channelID, requestTypeID := newRequestTypeValidationFixture(t)

	req := testutils.CreateJSONRequest(t, http.MethodPut,
		fmt.Sprintf("/api/channels/%d/request-types/%d/fields", channelID, requestTypeID),
		json.RawMessage(`[{"field_identifier":"description","field_type":"default","display_order":0}]`))
	req.SetPathValue("channel_id", testutils.IntToString(channelID))
	req.SetPathValue("id", testutils.IntToString(requestTypeID))

	rr := testutils.ExecuteAuthenticatedRequest(t, handler.UpdateFields, req, nil)
	testutils.AssertValidationError(t, rr, "a visible title field or a title template is required")
}
