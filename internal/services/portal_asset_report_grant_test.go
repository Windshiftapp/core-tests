//go:build test

package services

import (
	"context"
	"fmt"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"windshift/internal/database"
)

// TestGetCustomFieldsForChannelRequiresReportSetGrant covers the asset-report
// exposure path: a field referenced by a form-mode report must not stay
// exposed after the report's own asset set loses its portal grant, even when
// the field points at a different (granted) set.
func TestGetCustomFieldsForChannelRequiresReportSetGrant(t *testing.T) {
	db, err := database.NewSQLiteDB(filepath.Join(t.TempDir(), "report-grant.db"))
	if err != nil {
		t.Fatalf("NewSQLiteDB: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if err := db.Initialize(); err != nil {
		t.Fatalf("Initialize: %v", err)
	}
	// A single read connection makes a nested query while the report cursor is
	// open stall; the grant check must live in the report query itself.
	db.GetDB().SetMaxOpenConns(1)
	db.GetDB().SetMaxIdleConns(1)

	insertID := func(label, query string, args ...interface{}) int {
		t.Helper()
		var id int
		if err := db.QueryRowWrite(query, args...).Scan(&id); err != nil {
			t.Fatalf("insert %s: %v", label, err)
		}
		return id
	}

	workspaceID := insertID("workspace", `INSERT INTO workspaces (name, key) VALUES ('Report grant', 'RGR') RETURNING id`)
	itemTypeID := insertID("item type", `INSERT INTO item_types (name) VALUES ('Report grant type') RETURNING id`)
	configSetID := insertID("configuration set", `INSERT INTO configuration_sets (name) VALUES ('Report grant config') RETURNING id`)
	screenID := insertID("screen", `INSERT INTO screens (name) VALUES ('Report grant screen') RETURNING id`)
	channelID := insertID("channel", `
		INSERT INTO channels (name, type, direction, status, config)
		VALUES ('Report grant portal', 'portal', 'inbound', 'enabled', ?) RETURNING id
	`, fmt.Sprintf(`{"portal_workspace_ids":[%d]}`, workspaceID))
	if _, err := db.ExecWrite(`INSERT INTO workspace_configuration_sets (workspace_id, configuration_set_id) VALUES (?, ?)`, workspaceID, configSetID); err != nil {
		t.Fatalf("bind workspace configuration: %v", err)
	}
	if _, err := db.ExecWrite(`INSERT INTO configuration_set_item_types (configuration_set_id, item_type_id, create_screen_id) VALUES (?, ?, ?)`, configSetID, itemTypeID, screenID); err != nil {
		t.Fatalf("bind item type screen: %v", err)
	}

	// The field points at its own (granted) set; the report points at another
	// set whose grant is the exposure switch under test.
	fieldSetID := insertID("field asset set", `INSERT INTO asset_management_sets (name) VALUES ('Field set') RETURNING id`)
	reportSetID := insertID("report asset set", `INSERT INTO asset_management_sets (name) VALUES ('Report set') RETURNING id`)
	if _, err := db.ExecWrite(`INSERT INTO asset_set_portal_access (set_id) VALUES (?)`, fieldSetID); err != nil {
		t.Fatalf("grant field set portal access: %v", err)
	}
	fieldID := insertID("asset field", `
		INSERT INTO custom_field_definitions (name, field_type, options)
		VALUES ('Component', 'asset', ?) RETURNING id
	`, fmt.Sprintf(`{"asset_set_id":%d}`, fieldSetID))
	if _, err := db.ExecWrite(`INSERT INTO screen_fields (screen_id, field_type, field_identifier) VALUES (?, 'custom', ?)`, screenID, strconv.Itoa(fieldID)); err != nil {
		t.Fatalf("insert screen field: %v", err)
	}
	reportID := insertID("asset report", `
		INSERT INTO asset_reports (channel_id, asset_set_id, name, is_active, run_mode, item_type_id, workspace_id)
		VALUES (?, ?, 'Form report', true, 'form', ?, ?) RETURNING id
	`, channelID, reportSetID, itemTypeID, workspaceID)
	if _, err := db.ExecWrite(`
		INSERT INTO asset_report_fields (asset_report_id, field_identifier, field_type, display_order)
		VALUES (?, ?, 'custom', 1)
	`, reportID, strconv.Itoa(fieldID)); err != nil {
		t.Fatalf("insert asset report field: %v", err)
	}

	contains := func(fields []int, want int) bool {
		for _, id := range fields {
			if id == want {
				return true
			}
		}
		return false
	}
	fieldIDs := func() []int {
		t.Helper()
		type result struct {
			ids []int
			err error
		}
		done := make(chan result, 1)
		go func() {
			definitions, err := NewPortalService(db).GetCustomFieldsForChannel(context.Background(), channelID, nil, nil, true)
			if err != nil {
				done <- result{err: err}
				return
			}
			ids := make([]int, 0, len(definitions))
			for _, definition := range definitions {
				ids = append(ids, definition.ID)
			}
			done <- result{ids: ids}
		}()
		select {
		case res := <-done:
			if res.err != nil {
				t.Fatalf("GetCustomFieldsForChannel: %v", res.err)
			}
			return res.ids
		case <-time.After(10 * time.Second):
			t.Fatal("GetCustomFieldsForChannel stalled with a single read connection")
			return nil
		}
	}

	if contains(fieldIDs(), fieldID) {
		t.Fatal("field exposed through a report whose set has no portal grant")
	}

	if _, err := db.ExecWrite(`INSERT INTO asset_set_portal_access (set_id) VALUES (?)`, reportSetID); err != nil {
		t.Fatalf("grant report set portal access: %v", err)
	}
	if !contains(fieldIDs(), fieldID) {
		t.Fatal("field not exposed after the report's set grant was added")
	}
}
