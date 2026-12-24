package repository

import (
	"context"
	"encoding/json"
	"fmt"
	"reflect"
	"testing"
	"time"

	"windshift/internal/cql"
	"windshift/internal/models"
	"windshift/internal/testutils"
)

func TestCompareAndSwapRowCustomFieldsPreservesConcurrentEdit(t *testing.T) {
	tdb := testutils.CreateTestDB(t, true)
	defer tdb.Close()
	db := tdb.GetDatabase()

	var workspaceID, itemID int
	if err := db.QueryRowWrite(`INSERT INTO workspaces (name, key) VALUES ('CFV CAS', 'CAS') RETURNING id`).Scan(&workspaceID); err != nil {
		t.Fatalf("insert workspace: %v", err)
	}
	if err := db.QueryRowWrite(`
		INSERT INTO items (workspace_id, workspace_item_number, title, description, frac_index, custom_field_values)
		VALUES (?, 1, 'Concurrent cleanup', '', 'a', '{"91":"remove","7":"old"}') RETURNING id
	`, workspaceID).Scan(&itemID); err != nil {
		t.Fatalf("insert item: %v", err)
	}

	repo := NewCustomFieldRepository(db)
	rows, err := repo.ListRowsWithCustomFieldsPageByKey("items", 0, "91", 10)
	if err != nil || len(rows) != 1 {
		t.Fatalf("load cleanup row: rows=%v err=%v", rows, err)
	}
	stale := rows[0].Value
	concurrent := `{"91":"remove","7":"new","8":"added"}`
	if _, err := db.ExecWrite(`UPDATE items SET custom_field_values = ? WHERE id = ?`, concurrent, itemID); err != nil {
		t.Fatalf("apply concurrent edit: %v", err)
	}

	swapped, err := repo.CompareAndSwapRowCustomFields("items", itemID, stale, `{"7":"old"}`)
	if err != nil {
		t.Fatalf("stale compare and swap: %v", err)
	}
	if swapped {
		t.Fatal("stale compare and swap succeeded, want concurrent edit preserved")
	}
	assertRowCustomFields(t, repo, itemID, map[string]any{"91": "remove", "7": "new", "8": "added"})

	current, found, err := repo.FindRowCustomFields("items", itemID)
	if err != nil || !found {
		t.Fatalf("reload current custom fields: found=%v err=%v", found, err)
	}
	swapped, err = repo.CompareAndSwapRowCustomFields("items", itemID, current, `{"7":"new","8":"added"}`)
	if err != nil || !swapped {
		t.Fatalf("current compare and swap: swapped=%v err=%v", swapped, err)
	}
	assertRowCustomFields(t, repo, itemID, map[string]any{"7": "new", "8": "added"})
}

func assertRowCustomFields(t *testing.T, repo *CustomFieldRepository, itemID int, want map[string]any) {
	t.Helper()
	raw, found, err := repo.FindRowCustomFields("items", itemID)
	if err != nil || !found {
		t.Fatalf("find item custom fields: found=%v err=%v", found, err)
	}
	var got map[string]any
	if err := json.Unmarshal([]byte(raw), &got); err != nil {
		t.Fatalf("decode item custom fields: %v", err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("custom fields = %v, want %v", got, want)
	}
}

// TestCQLCustomFieldMapKeepsEveryIDForDuplicateNames pins that the generator's
// custom-field catalog indexes every definition by id. Two live fields may share
// a name, and deleting one must invalidate only its own cfid_<id>.
func TestCQLCustomFieldMapKeepsEveryIDForDuplicateNames(t *testing.T) {
	tdb := testutils.CreateTestDB(t, true)
	defer tdb.Close()
	db := tdb.GetDatabase()

	repo := NewCustomFieldRepository(db)
	now := time.Now().UTC()
	firstID, err := repo.Create(&models.CustomFieldDefinition{Name: "Risk", FieldType: "text"}, now)
	if err != nil {
		t.Fatalf("create first Risk: %v", err)
	}
	secondID, err := repo.Create(&models.CustomFieldDefinition{Name: "Risk", FieldType: "text"}, now)
	if err != nil {
		t.Fatalf("create second Risk: %v", err)
	}

	itemRepo := NewItemRepository(db)
	cfMap, err := itemRepo.GetCQLCustomFieldMapContext(context.Background())
	if err != nil {
		t.Fatalf("build custom field map: %v", err)
	}

	compile := func(id int64) error {
		_, _, err := cql.NewEvaluator(nil, cfMap, "sqlite").EvaluateToSQL(fmt.Sprintf("cfid_%d = \"high\"", id))
		return err
	}
	if err := compile(firstID); err != nil {
		t.Fatalf("first live id should compile: %v", err)
	}
	if err := compile(secondID); err != nil {
		t.Fatalf("second live id should compile: %v", err)
	}

	if err := repo.Delete(int(firstID)); err != nil {
		t.Fatalf("delete first Risk: %v", err)
	}
	cfMap, err = itemRepo.GetCQLCustomFieldMapContext(context.Background())
	if err != nil {
		t.Fatalf("rebuild custom field map: %v", err)
	}
	if err := compile(firstID); err == nil {
		t.Fatalf("deleted id %d should not compile", firstID)
	}
	if err := compile(secondID); err != nil {
		t.Fatalf("surviving id %d should still compile: %v", secondID, err)
	}
}
