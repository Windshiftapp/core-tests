//go:build test

package services

import (
	"context"
	"testing"

	"windshift/internal/testutils"
)

// A field row that cannot be decoded must surface as an error, not be silently
// skipped into an incomplete required-field schema (WI-2339). The manager and
// portal readers share one decoder, so the failure is no longer swallowed.
func TestGetRequestTypeFieldsSurfacesDecodeFailure(t *testing.T) {
	db := newPortalServiceTestDB(t)

	workspaceID := int(testutils.InsertID(t, db, `
		INSERT INTO workspaces (name, key) VALUES ('Field decode workspace', 'FDW')
	`))
	channelID := int(testutils.InsertID(t, db, `
		INSERT INTO channels (name, type, direction, status, config)
		VALUES ('Field decode channel', 'portal', 'inbound', 'enabled', '{}')
	`))
	itemTypeID := int(testutils.InsertID(t, db, `
		INSERT INTO item_types (name) VALUES ('Field decode item type')
	`))
	requestTypeID := int(testutils.InsertID(t, db, `
		INSERT INTO request_types (channel_id, name, item_type_id, workspace_id, is_active)
		VALUES (?, 'Field decode request', ?, ?, true)
	`, channelID, itemTypeID, workspaceID))

	// is_required has numeric affinity; a non-boolean string cannot be scanned
	// into the bool field and reproduces the row the old reader skipped.
	if _, err := db.ExecWrite(`
		INSERT INTO request_type_fields (request_type_id, field_identifier, field_type, is_required, display_order)
		VALUES (?, 'title', 'default', 'not-a-bool', 0)
	`, requestTypeID); err != nil {
		t.Fatalf("insert corrupt request type field: %v", err)
	}

	fields, err := NewPortalService(db).GetRequestTypeFields(context.Background(), requestTypeID)
	if err == nil {
		t.Fatalf("GetRequestTypeFields = %+v, want an error for an undecodable row", fields)
	}
}
