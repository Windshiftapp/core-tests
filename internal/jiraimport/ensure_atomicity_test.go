//go:build test

package jiraimport

import (
	"testing"

	"windshift/internal/blobstore"
	"windshift/internal/models"
	"windshift/internal/testutils"
)

// WI-1152: a failure while building an imported entity must roll the whole
// entity back, not leave a partial row that a retry silently reuses.

func TestEnsureConfiguredScreenRollsBackOnFieldFailure(t *testing.T) {
	tdb := testutils.CreateTestDB(t, true)
	defer func() { _ = tdb.Close() }()
	service := New(tdb.Database, blobstore.Disabled())

	failSecondScreenField(t, tdb)

	if _, _, err := service.EnsureConfiguredScreen("Atomic screen", "test", []ScreenField{
		{Type: "system", Identifier: "title", Required: true},
		{Type: "system", Identifier: "description"},
	}); err == nil {
		t.Fatal("EnsureConfiguredScreen succeeded despite the forced field failure")
	}

	var screens, orphanFields int
	if err := tdb.QueryRow(`SELECT COUNT(*) FROM screens WHERE name = ?`, "Atomic screen").Scan(&screens); err != nil {
		t.Fatalf("count screens: %v", err)
	}
	if err := tdb.QueryRow(`
		SELECT COUNT(*) FROM screen_fields sf
		LEFT JOIN screens s ON s.id = sf.screen_id
		WHERE s.id IS NULL
	`).Scan(&orphanFields); err != nil {
		t.Fatalf("count orphan screen fields: %v", err)
	}
	if screens != 0 || orphanFields != 0 {
		t.Fatalf("screens/orphan fields = %d/%d, want 0/0 after rollback", screens, orphanFields)
	}
}

func TestEnsureRequestTypeRollsBackOnFieldFailure(t *testing.T) {
	tdb := testutils.CreateTestDB(t, true)
	defer func() { _ = tdb.Close() }()
	service := New(tdb.Database, blobstore.Disabled())

	var channelID int
	if err := tdb.QueryRowWrite(`
		INSERT INTO channels (name, type, direction) VALUES ('Atomic channel', 'email', 'inbound') RETURNING id
	`).Scan(&channelID); err != nil {
		t.Fatalf("create channel: %v", err)
	}
	var itemTypeID int
	if err := tdb.QueryRowWrite(`INSERT INTO item_types (name) VALUES ('Atomic type') RETURNING id`).Scan(&itemTypeID); err != nil {
		t.Fatalf("create item type: %v", err)
	}
	failSecondRequestTypeField(t, tdb)

	if _, _, err := service.EnsureRequestType(&models.RequestType{
		ChannelID:  channelID,
		ItemTypeID: itemTypeID,
		Name:       "Atomic request type",
	}, models.RequestTypeConfig{}); err == nil {
		t.Fatal("EnsureRequestType succeeded despite the forced field failure")
	}

	var requestTypes, orphanFields int
	if err := tdb.QueryRow(`SELECT COUNT(*) FROM request_types WHERE channel_id = ?`, channelID).Scan(&requestTypes); err != nil {
		t.Fatalf("count request types: %v", err)
	}
	if err := tdb.QueryRow(`
		SELECT COUNT(*) FROM request_type_fields rf
		LEFT JOIN request_types rt ON rt.id = rf.request_type_id
		WHERE rt.id IS NULL
	`).Scan(&orphanFields); err != nil {
		t.Fatalf("count orphan request type fields: %v", err)
	}
	if requestTypes != 0 || orphanFields != 0 {
		t.Fatalf("request_types/orphan fields = %d/%d, want 0/0 after rollback", requestTypes, orphanFields)
	}
}

func failSecondScreenField(t *testing.T, tdb *testutils.TestDB) {
	t.Helper()
	if tdb.Engine == "postgres" {
		if _, err := tdb.ExecWrite(`
			CREATE FUNCTION fail_second_screen_field() RETURNS trigger AS $$
			BEGIN
				IF NEW.display_order = 2 THEN
					RAISE EXCEPTION 'forced screen field failure';
				END IF;
				RETURN NEW;
			END;
			$$ LANGUAGE plpgsql
		`); err != nil {
			t.Fatalf("create failure function: %v", err)
		}
		if _, err := tdb.ExecWrite(`
			CREATE TRIGGER fail_second_screen_field
			BEFORE INSERT ON screen_fields
			FOR EACH ROW EXECUTE FUNCTION fail_second_screen_field()
		`); err != nil {
			t.Fatalf("create failure trigger: %v", err)
		}
		return
	}
	if _, err := tdb.ExecWrite(`
		CREATE TRIGGER fail_second_screen_field
		BEFORE INSERT ON screen_fields
		WHEN NEW.display_order = 2
		BEGIN
			SELECT RAISE(ABORT, 'forced screen field failure');
		END
	`); err != nil {
		t.Fatalf("create failure trigger: %v", err)
	}
}

func failSecondRequestTypeField(t *testing.T, tdb *testutils.TestDB) {
	t.Helper()
	if tdb.Engine == "postgres" {
		if _, err := tdb.ExecWrite(`
			CREATE FUNCTION fail_second_request_type_field() RETURNS trigger AS $$
			BEGIN
				IF NEW.display_order = 2 THEN
					RAISE EXCEPTION 'forced request type field failure';
				END IF;
				RETURN NEW;
			END;
			$$ LANGUAGE plpgsql
		`); err != nil {
			t.Fatalf("create failure function: %v", err)
		}
		if _, err := tdb.ExecWrite(`
			CREATE TRIGGER fail_second_request_type_field
			BEFORE INSERT ON request_type_fields
			FOR EACH ROW EXECUTE FUNCTION fail_second_request_type_field()
		`); err != nil {
			t.Fatalf("create failure trigger: %v", err)
		}
		return
	}
	if _, err := tdb.ExecWrite(`
		CREATE TRIGGER fail_second_request_type_field
		BEFORE INSERT ON request_type_fields
		WHEN NEW.display_order = 2
		BEGIN
			SELECT RAISE(ABORT, 'forced request type field failure');
		END
	`); err != nil {
		t.Fatalf("create failure trigger: %v", err)
	}
}
