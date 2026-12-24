//go:build test

package v2

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"windshift/internal/contextkeys"
	"windshift/internal/database"
	"windshift/internal/models"
	"windshift/internal/services"
	"windshift/internal/testutils"
)

func TestAssetTypeListIncludeFieldsExpandsActivePageOnly(t *testing.T) {
	t.Parallel()
	tdb := testutils.CreateTestDB(t, true)
	t.Cleanup(func() { _ = tdb.Close() })
	data := tdb.SeedTestData(t)
	db := tdb.GetDatabase()

	var setID int
	if err := db.QueryRowWrite(`INSERT INTO asset_management_sets (name, created_by) VALUES ('Field set', ?) RETURNING id`, data.UserID).Scan(&setID); err != nil {
		t.Fatal(err)
	}
	var adminRoleID int
	if err := db.QueryRow(`SELECT id FROM asset_roles WHERE name = 'Administrator'`).Scan(&adminRoleID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO user_asset_set_roles (user_id, set_id, role_id, granted_by) VALUES (?, ?, ?, ?)`, data.UserID, setID, adminRoleID, data.UserID); err != nil {
		t.Fatal(err)
	}
	var deniedID int
	if err := db.QueryRowWrite(`INSERT INTO users (email, username, first_name, last_name, is_active) VALUES ('denied-assets@example.test', 'denied-assets', 'Denied', 'Assets', true) RETURNING id`).Scan(&deniedID); err != nil {
		t.Fatal(err)
	}

	fieldIDs := make([]int, 0)
	for _, name := range []string{"Owner", "Owner", "Serial"} {
		var id int
		if err := db.QueryRowWrite(`INSERT INTO custom_field_definitions (name, field_type) VALUES (?, 'text') RETURNING id`, name).Scan(&id); err != nil {
			t.Fatal(err)
		}
		fieldIDs = append(fieldIDs, id)
	}
	createType := func(name string, active bool, order int, fields ...int) int {
		t.Helper()
		var id int
		if err := db.QueryRowWrite(`INSERT INTO asset_types (set_id, name, display_order, is_active) VALUES (?, ?, ?, ?) RETURNING id`, setID, name, order, active).Scan(&id); err != nil {
			t.Fatal(err)
		}
		for index, fieldID := range fields {
			if _, err := db.Exec(`INSERT INTO asset_type_fields (asset_type_id, custom_field_id, is_required, display_order) VALUES (?, ?, false, ?)`, id, fieldID, index); err != nil {
				t.Fatal(err)
			}
		}
		return id
	}
	active1 := createType("Active 1", true, 0, fieldIDs[0], fieldIDs[2])
	inactive := createType("Inactive", false, 1, fieldIDs[1])
	active2 := createType("Active 2", true, 2, fieldIDs[1])
	inactive2 := createType("Inactive 2", false, 3, fieldIDs[0])

	counting := testutils.CountQueries(db)
	permissions, err := services.NewPermissionService(counting, services.DefaultPermissionCacheConfig())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = permissions.Close() })
	app := services.NewAssetApplicationService(counting, permissions, nil, nil)
	routes := buildRoutes(Deps{Assets: app})
	var listRoute *route
	for i := range routes {
		if routes[i].Method == http.MethodGet && routes[i].Path == "/asset-sets/{asset_set_id}/types" {
			listRoute = &routes[i]
			break
		}
	}
	if listRoute == nil {
		t.Fatal("asset type list route not registered")
	}
	call := func(userID int, query string) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(http.MethodGet, "/api/v2/asset-sets/"+strconv.Itoa(setID)+"/types?"+query, nil)
		req.SetPathValue("asset_set_id", strconv.Itoa(setID))
		req = req.WithContext(context.WithValue(req.Context(), contextkeys.User, &models.User{ID: userID}))
		recorder := httptest.NewRecorder()
		Adapt(listRoute.handler).ServeHTTP(recorder, req)
		return recorder
	}

	// Default response keeps the existing shape: no fields, no field query.
	counting.ResetQueries()
	defaultRec := call(data.UserID, "page_size=2")
	if defaultRec.Code != http.StatusOK {
		t.Fatalf("default status=%d body=%s", defaultRec.Code, defaultRec.Body.String())
	}
	if got := counting.CountQueriesContaining("FROM asset_type_fields atf"); got != 0 {
		t.Fatalf("default list issued %d field queries", got)
	}
	var defaultBody struct {
		Data []models.AssetType `json:"data"`
	}
	if err := json.Unmarshal(defaultRec.Body.Bytes(), &defaultBody); err != nil {
		t.Fatal(err)
	}
	if len(defaultBody.Data) != 2 || defaultBody.Data[0].Fields != nil {
		t.Fatalf("default page = %+v", defaultBody.Data)
	}

	// Expanded page expands only active types on the authorized page.
	counting.ResetQueries()
	expanded := call(data.UserID, "page_size=2&include_fields=true")
	if expanded.Code != http.StatusOK {
		t.Fatalf("expanded status=%d body=%s", expanded.Code, expanded.Body.String())
	}
	if got := counting.CountQueriesContaining("FROM asset_type_fields atf"); got != 1 {
		t.Fatalf("expanded page issued %d field queries, want 1", got)
	}
	var expandedBody struct {
		Data       []models.AssetType `json:"data"`
		Pagination paginationDocument `json:"pagination"`
	}
	if err := json.Unmarshal(expanded.Body.Bytes(), &expandedBody); err != nil {
		t.Fatal(err)
	}
	if len(expandedBody.Data) != 2 || expandedBody.Data[0].ID != active1 || expandedBody.Data[1].ID != inactive {
		t.Fatalf("expanded page types = %+v", expandedBody.Data)
	}
	if len(expandedBody.Data[0].Fields) != 2 || expandedBody.Data[0].Fields[0].CustomFieldID != fieldIDs[0] || expandedBody.Data[0].Fields[1].CustomFieldID != fieldIDs[2] {
		t.Fatalf("active type fields = %+v", expandedBody.Data[0].Fields)
	}
	if expandedBody.Data[1].Fields != nil {
		t.Fatalf("inactive type expanded fields: %+v", expandedBody.Data[1].Fields)
	}

	counting.ResetQueries()
	second := call(data.UserID, "page=2&page_size=2&include_fields=true")
	if second.Code != http.StatusOK {
		t.Fatalf("second page status=%d body=%s", second.Code, second.Body.String())
	}
	if got := counting.CountQueriesContaining("FROM asset_type_fields atf"); got != 1 {
		t.Fatalf("second page issued %d field queries, want 1", got)
	}
	var secondBody struct {
		Data []models.AssetType `json:"data"`
	}
	if err := json.Unmarshal(second.Body.Bytes(), &secondBody); err != nil {
		t.Fatal(err)
	}
	if len(secondBody.Data) != 2 || secondBody.Data[0].ID != active2 || len(secondBody.Data[0].Fields) != 1 || secondBody.Data[0].Fields[0].CustomFieldID != fieldIDs[1] || secondBody.Data[1].ID != inactive2 || secondBody.Data[1].Fields != nil {
		t.Fatalf("second expanded page = %+v", secondBody.Data)
	}

	// A page with only inactive types performs no field query.
	counting.ResetQueries()
	third := call(data.UserID, "page=3&page_size=2&include_fields=true")
	if third.Code != http.StatusOK {
		t.Fatalf("third page status=%d body=%s", third.Code, third.Body.String())
	}
	if got := counting.CountQueriesContaining("FROM asset_type_fields atf"); got != 0 {
		t.Fatalf("inactive-only page issued %d field queries", got)
	}

	// Set authorization still gates the expanded read.
	denied := call(deniedID, "page_size=2&include_fields=true")
	if denied.Code != http.StatusNotFound || strings.Contains(denied.Body.String(), "Active 1") {
		t.Fatalf("denied expanded status=%d body=%s", denied.Code, denied.Body.String())
	}
}

type failingBatchAssetFieldsDB struct {
	database.Database
}

func (db *failingBatchAssetFieldsDB) Query(query string, args ...any) (*sql.Rows, error) {
	if strings.Contains(query, "FROM asset_type_fields atf") && strings.Contains(query, "IN (") {
		return nil, errors.New("batch field expansion unavailable")
	}
	return db.Database.Query(query, args...)
}

func TestAssetTypeListIncludeFieldsReportsExpansionFailure(t *testing.T) {
	t.Parallel()
	tdb := testutils.CreateTestDB(t, true)
	t.Cleanup(func() { _ = tdb.Close() })
	data := tdb.SeedTestData(t)
	db := tdb.GetDatabase()
	var setID int
	if err := db.QueryRowWrite(`INSERT INTO asset_management_sets (name, created_by) VALUES ('Failure set', ?) RETURNING id`, data.UserID).Scan(&setID); err != nil {
		t.Fatal(err)
	}
	var adminRoleID int
	if err := db.QueryRow(`SELECT id FROM asset_roles WHERE name = 'Administrator'`).Scan(&adminRoleID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO user_asset_set_roles (user_id, set_id, role_id, granted_by) VALUES (?, ?, ?, ?)`, data.UserID, setID, adminRoleID, data.UserID); err != nil {
		t.Fatal(err)
	}
	var fieldID, typeID int
	if err := db.QueryRowWrite(`INSERT INTO custom_field_definitions (name, field_type) VALUES ('Owner', 'text') RETURNING id`).Scan(&fieldID); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRowWrite(`INSERT INTO asset_types (set_id, name, is_active) VALUES (?, 'Active', true) RETURNING id`, setID).Scan(&typeID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO asset_type_fields (asset_type_id, custom_field_id, is_required, display_order) VALUES (?, ?, false, 0)`, typeID, fieldID); err != nil {
		t.Fatal(err)
	}

	failing := &failingBatchAssetFieldsDB{Database: db}
	permissions, err := services.NewPermissionService(failing, services.DefaultPermissionCacheConfig())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = permissions.Close() })
	app := services.NewAssetApplicationService(failing, permissions, nil, nil)
	routes := buildRoutes(Deps{Assets: app})
	var listRoute *route
	for i := range routes {
		if routes[i].Method == http.MethodGet && routes[i].Path == "/asset-sets/{asset_set_id}/types" {
			listRoute = &routes[i]
			break
		}
	}
	if listRoute == nil {
		t.Fatal("asset type list route not registered")
	}
	req := httptest.NewRequest(http.MethodGet, "/api/v2/asset-sets/"+strconv.Itoa(setID)+"/types?include_fields=true", nil)
	req.SetPathValue("asset_set_id", strconv.Itoa(setID))
	req = req.WithContext(context.WithValue(req.Context(), contextkeys.User, &models.User{ID: data.UserID}))
	recorder := httptest.NewRecorder()
	Adapt(listRoute.handler).ServeHTTP(recorder, req)
	if recorder.Code != http.StatusInternalServerError {
		t.Fatalf("expanded list status=%d body=%s, want 500", recorder.Code, recorder.Body.String())
	}
}
