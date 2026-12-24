//go:build test

package handlers

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"windshift/internal/models"
	"windshift/internal/testutils"
	"windshift/internal/testutils/factory"
)

// newItemHandlerWithSeed constructs an ItemHandler + seeds the default test
// data. Returns the handler and the TestDataSet so callers can reference IDs.
func newItemHandlerWithSeed(t *testing.T, tdb *testutils.TestDB) (*ItemHandler, testutils.TestDataSet) {
	t.Helper()
	data := tdb.SeedTestData(t)
	permService, actTracker, notifService := createTestServices(t, *tdb)
	handler := NewItemHandler(tdb.GetDatabase(), permService, actTracker, notifService)
	return handler, data
}

// seedScheduleableItem creates an item through the production path in the
// default workspace and returns its ID. The workspace_item_number is
// production-assigned, so repeated seeds never collide. An empty description
// is stored exactly as production stores it for description-less items.
func seedScheduleableItem(t *testing.T, tdb *testutils.TestDB, data testutils.TestDataSet, _ int) int {
	t.Helper()
	f := factory.NewTestFactory(tdb.GetDatabase())
	itemID, err := f.CreateItem(factory.CreateItemOpts{
		WorkspaceID: data.WorkspaceID,
		Title:       "Schedulable",
		StatusID:    &data.StatusID,
		PriorityID:  &data.PriorityID,
		CreatorID:   &data.UserID,
	})
	if err != nil {
		t.Fatalf("seed item: %v", err)
	}
	return itemID
}

// --- ScheduleItem -----------------------------------------------------------

func TestItemHandler_ScheduleItem_Success(t *testing.T) {
	tdb := testutils.CreateTestDB(t, true)
	defer tdb.Close()

	handler, data := newItemHandlerWithSeed(t, tdb)
	itemID := seedScheduleableItem(t, tdb, data, 1)

	body := ScheduleCalendarRequest{
		UserID:          data.UserID,
		WorkspaceID:     data.WorkspaceID,
		ScheduledDate:   "2026-04-20",
		ScheduledTime:   "09:00",
		DurationMinutes: 45,
		Notes:           "Morning focus block",
	}
	req := testutils.CreateJSONRequest(t, "POST", fmt.Sprintf("/api/items/%d/schedule", itemID), body)
	req.SetPathValue("id", testutils.IntToString(itemID))
	rr := testutils.ExecuteAuthenticatedRequest(t, handler.ScheduleItem, req, nil)

	rr.AssertStatusCode(http.StatusOK)

	// Verify the DB row picked up the calendar entry.
	var stored string
	if err := tdb.QueryRow("SELECT calendar_data FROM items WHERE id = ?", itemID).Scan(&stored); err != nil {
		t.Fatalf("read back: %v", err)
	}
	var entries []models.CalendarScheduleEntry
	if err := json.Unmarshal([]byte(stored), &entries); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if len(entries) != 1 {
		t.Fatalf("Expected 1 calendar entry, got %d", len(entries))
	}
	if entries[0].ScheduledDate != "2026-04-20" || entries[0].Notes != "Morning focus block" {
		t.Errorf("Stored entry not as expected: %+v", entries[0])
	}
}

func TestItemHandler_ScheduleItem_ReplacesExistingForSameUser(t *testing.T) {
	tdb := testutils.CreateTestDB(t, true)
	defer tdb.Close()

	handler, data := newItemHandlerWithSeed(t, tdb)
	itemID := seedScheduleableItem(t, tdb, data, 1)

	// Pre-populate the item with a schedule for user 1 on a different date.
	existing := []models.CalendarScheduleEntry{{
		UserID:        data.UserID,
		WorkspaceID:   data.WorkspaceID,
		ScheduledDate: "2025-01-01",
		CreatedAt:     "2025-01-01T00:00:00Z",
	}}
	blob, _ := json.Marshal(existing)
	if _, err := tdb.Exec("UPDATE items SET calendar_data = ? WHERE id = ?", string(blob), itemID); err != nil {
		t.Fatalf("seed existing schedule: %v", err)
	}

	body := ScheduleCalendarRequest{
		UserID:        data.UserID,
		WorkspaceID:   data.WorkspaceID,
		ScheduledDate: "2026-05-01",
	}
	req := testutils.CreateJSONRequest(t, "POST", fmt.Sprintf("/api/items/%d/schedule", itemID), body)
	req.SetPathValue("id", testutils.IntToString(itemID))
	rr := testutils.ExecuteAuthenticatedRequest(t, handler.ScheduleItem, req, nil)

	rr.AssertStatusCode(http.StatusOK)

	var stored string
	if err := tdb.QueryRow("SELECT calendar_data FROM items WHERE id = ?", itemID).Scan(&stored); err != nil {
		t.Fatalf("read back: %v", err)
	}
	var entries []models.CalendarScheduleEntry
	if err := json.Unmarshal([]byte(stored), &entries); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if len(entries) != 1 {
		t.Fatalf("Expected old entry to be replaced (1 entry), got %d", len(entries))
	}
	if entries[0].ScheduledDate != "2026-05-01" {
		t.Errorf("Expected latest date 2026-05-01, got %q", entries[0].ScheduledDate)
	}
}

func TestItemHandler_ScheduleItem_NonExistentItem(t *testing.T) {
	tdb := testutils.CreateTestDB(t, true)
	defer tdb.Close()

	handler, data := newItemHandlerWithSeed(t, tdb)

	body := ScheduleCalendarRequest{
		UserID:        data.UserID,
		WorkspaceID:   data.WorkspaceID,
		ScheduledDate: "2026-04-20",
	}
	req := testutils.CreateJSONRequest(t, "POST", "/api/items/99999/schedule", body)
	req.SetPathValue("id", "99999")
	rr := testutils.ExecuteAuthenticatedRequest(t, handler.ScheduleItem, req, nil)

	rr.AssertStatusCode(http.StatusNotFound)
}

func TestItemHandler_ScheduleItem_Unauthenticated(t *testing.T) {
	tdb := testutils.CreateTestDB(t, true)
	defer tdb.Close()

	handler, data := newItemHandlerWithSeed(t, tdb)
	itemID := seedScheduleableItem(t, tdb, data, 1)

	body := ScheduleCalendarRequest{UserID: data.UserID, WorkspaceID: data.WorkspaceID, ScheduledDate: "2026-04-20"}
	req := testutils.CreateJSONRequest(t, "POST", fmt.Sprintf("/api/items/%d/schedule", itemID), body)
	req.SetPathValue("id", testutils.IntToString(itemID))
	rr := testutils.ExecuteRequest(t, handler.ScheduleItem, req)

	rr.AssertStatusCode(http.StatusUnauthorized)
}

// --- UnscheduleItem ---------------------------------------------------------

func TestItemHandler_UnscheduleItem_Success(t *testing.T) {
	tdb := testutils.CreateTestDB(t, true)
	defer tdb.Close()

	handler, data := newItemHandlerWithSeed(t, tdb)
	itemID := seedScheduleableItem(t, tdb, data, 1)

	// Seed a schedule to unschedule.
	existing := []models.CalendarScheduleEntry{{
		UserID:        data.UserID,
		WorkspaceID:   data.WorkspaceID,
		ScheduledDate: "2026-04-20",
		CreatedAt:     "2026-04-19T00:00:00Z",
	}}
	blob, _ := json.Marshal(existing)
	if _, err := tdb.Exec("UPDATE items SET calendar_data = ? WHERE id = ?", string(blob), itemID); err != nil {
		t.Fatalf("seed schedule: %v", err)
	}

	req := testutils.CreateJSONRequest(t, "DELETE",
		fmt.Sprintf("/api/items/%d/schedule?user_id=%d", itemID, data.UserID), nil)
	req.SetPathValue("id", testutils.IntToString(itemID))
	rr := testutils.ExecuteAuthenticatedRequest(t, handler.UnscheduleItem, req, nil)

	rr.AssertStatusCode(http.StatusOK)

	var stored string
	if err := tdb.QueryRow("SELECT calendar_data FROM items WHERE id = ?", itemID).Scan(&stored); err != nil {
		t.Fatalf("read back: %v", err)
	}
	// The handler writes "[]" (empty JSON array) once the only entry is removed.
	if stored != "[]" {
		t.Errorf("Expected empty calendar_data after unschedule, got %q", stored)
	}
}

func TestItemHandler_UnscheduleItem_MissingUserIDParam(t *testing.T) {
	tdb := testutils.CreateTestDB(t, true)
	defer tdb.Close()

	handler, data := newItemHandlerWithSeed(t, tdb)
	itemID := seedScheduleableItem(t, tdb, data, 1)

	req := testutils.CreateJSONRequest(t, "DELETE", fmt.Sprintf("/api/items/%d/schedule", itemID), nil)
	req.SetPathValue("id", testutils.IntToString(itemID))
	rr := testutils.ExecuteAuthenticatedRequest(t, handler.UnscheduleItem, req, nil)

	rr.AssertStatusCode(http.StatusBadRequest)
}

func TestItemHandler_UnscheduleItem_InvalidUserIDParam(t *testing.T) {
	tdb := testutils.CreateTestDB(t, true)
	defer tdb.Close()

	handler, data := newItemHandlerWithSeed(t, tdb)
	itemID := seedScheduleableItem(t, tdb, data, 1)

	req := testutils.CreateJSONRequest(t, "DELETE",
		fmt.Sprintf("/api/items/%d/schedule?user_id=not-an-int", itemID), nil)
	req.SetPathValue("id", testutils.IntToString(itemID))
	rr := testutils.ExecuteAuthenticatedRequest(t, handler.UnscheduleItem, req, nil)

	rr.AssertStatusCode(http.StatusBadRequest)
}

func TestItemHandler_UnscheduleItem_ForbiddenForDifferentUser(t *testing.T) {
	tdb := testutils.CreateTestDB(t, true)
	defer tdb.Close()

	handler, data := newItemHandlerWithSeed(t, tdb)
	itemID := seedScheduleableItem(t, tdb, data, 1)

	// user_id=2 in the query, but the authenticated user is id=1 — the handler
	// must refuse to let one user modify another user's schedule.
	req := testutils.CreateJSONRequest(t, "DELETE", fmt.Sprintf("/api/items/%d/schedule?user_id=2", itemID), nil)
	req.SetPathValue("id", testutils.IntToString(itemID))
	rr := testutils.ExecuteAuthenticatedRequest(t, handler.UnscheduleItem, req, nil)

	rr.AssertStatusCode(http.StatusForbidden)
}

func TestItemHandler_UnscheduleItem_NoScheduleFound(t *testing.T) {
	tdb := testutils.CreateTestDB(t, true)
	defer tdb.Close()

	handler, data := newItemHandlerWithSeed(t, tdb)
	itemID := seedScheduleableItem(t, tdb, data, 1)
	// No calendar_data seeded — handler should 404 because there's nothing to remove.

	req := testutils.CreateJSONRequest(t, "DELETE",
		fmt.Sprintf("/api/items/%d/schedule?user_id=%d", itemID, data.UserID), nil)
	req.SetPathValue("id", testutils.IntToString(itemID))
	rr := testutils.ExecuteAuthenticatedRequest(t, handler.UnscheduleItem, req, nil)

	rr.AssertStatusCode(http.StatusNotFound)
}

// --- GetScheduledItems ------------------------------------------------------

func TestItemHandler_GetScheduledItems_ReturnsAuthedUsersSchedules(t *testing.T) {
	tdb := testutils.CreateTestDB(t, true)
	defer tdb.Close()

	handler, data := newItemHandlerWithSeed(t, tdb)
	itemID := seedScheduleableItem(t, tdb, data, 1)

	entries := []models.CalendarScheduleEntry{{
		UserID:        data.UserID,
		WorkspaceID:   data.WorkspaceID,
		ScheduledDate: "2026-04-20",
		ScheduledTime: "10:00",
		CreatedAt:     "2026-04-19T00:00:00Z",
	}}
	blob, _ := json.Marshal(entries)
	if _, err := tdb.Exec("UPDATE items SET calendar_data = ? WHERE id = ?", string(blob), itemID); err != nil {
		t.Fatalf("seed schedule: %v", err)
	}

	req := testutils.CreateJSONRequest(t, "GET", "/api/items/scheduled", nil)
	rr := testutils.ExecuteAuthenticatedRequest(t, handler.GetScheduledItems, req, nil)

	rr.AssertStatusCode(http.StatusOK)

	var result map[string][]map[string]interface{}
	rr.AssertJSONResponse(&result)
	entriesForDate, ok := result["2026-04-20"]
	if !ok || len(entriesForDate) != 1 {
		t.Fatalf("Expected one scheduled item on 2026-04-20, got %+v", result)
	}
}

func TestItemHandler_GetScheduledItems_HonoursDateRange(t *testing.T) {
	tdb := testutils.CreateTestDB(t, true)
	defer tdb.Close()

	handler, data := newItemHandlerWithSeed(t, tdb)
	itemID := seedScheduleableItem(t, tdb, data, 1)

	entries := []models.CalendarScheduleEntry{
		{UserID: data.UserID, WorkspaceID: data.WorkspaceID, ScheduledDate: "2026-01-10", CreatedAt: "x"},
		{UserID: data.UserID, WorkspaceID: data.WorkspaceID, ScheduledDate: "2026-04-20", CreatedAt: "x"},
	}
	blob, _ := json.Marshal(entries)
	if _, err := tdb.Exec("UPDATE items SET calendar_data = ? WHERE id = ?", string(blob), itemID); err != nil {
		t.Fatalf("seed: %v", err)
	}

	req := testutils.CreateJSONRequest(t, "GET", "/api/items/scheduled?start_date=2026-04-01&end_date=2026-04-30", nil)
	rr := testutils.ExecuteAuthenticatedRequest(t, handler.GetScheduledItems, req, nil)

	rr.AssertStatusCode(http.StatusOK)

	var result map[string][]map[string]interface{}
	rr.AssertJSONResponse(&result)

	if _, earlyIncluded := result["2026-01-10"]; earlyIncluded {
		t.Error("Schedule outside the date range should have been filtered out")
	}
	if _, lateIncluded := result["2026-04-20"]; !lateIncluded {
		t.Error("Schedule inside the date range was missing from the result")
	}
}

func TestItemHandler_ScheduleItem_ConcurrentUsersPreserveEntries(t *testing.T) {
	tdb := testutils.CreateTestDB(t, true)
	defer tdb.Close()

	handler, data := newItemHandlerWithSeed(t, tdb)
	itemID := seedScheduleableItem(t, tdb, data, 1)

	// Eight users with edit rights on the item, all scheduling at once. A
	// non-atomic read-modify-write loses all but the last writer's entry.
	const userCount = 8
	f := factory.NewTestFactory(tdb.GetDatabase())
	var adminRoleID int
	if err := tdb.QueryRow(`SELECT id FROM workspace_roles WHERE name = 'Administrator'`).Scan(&adminRoleID); err != nil {
		t.Fatalf("look up Administrator role: %v", err)
	}
	userIDs := []int{data.UserID}
	for i := 1; i < userCount; i++ {
		uid, err := f.CreateUser(nil)
		if err != nil {
			t.Fatalf("create user %d: %v", i, err)
		}
		if _, err := tdb.Exec(`INSERT INTO user_workspace_roles (user_id, workspace_id, role_id, granted_at) VALUES (?, ?, ?, CURRENT_TIMESTAMP)`, uid, data.WorkspaceID, adminRoleID); err != nil {
			t.Fatalf("grant role to user %d: %v", uid, err)
		}
		userIDs = append(userIDs, uid)
	}

	// Build requests up front so the goroutines only run the handler.
	recs := make([]*httptest.ResponseRecorder, len(userIDs))
	reqs := make([]*http.Request, len(userIDs))
	for i, uid := range userIDs {
		body := ScheduleCalendarRequest{
			UserID:        uid,
			WorkspaceID:   data.WorkspaceID,
			ScheduledDate: fmt.Sprintf("2026-06-%02d", 10+i),
		}
		req := testutils.CreateJSONRequest(t, "POST", fmt.Sprintf("/api/items/%d/schedule", itemID), body)
		req.SetPathValue("id", testutils.IntToString(itemID))
		reqs[i] = testutils.WithAuthContext(req, testutils.TestUserWithID(uid))
		recs[i] = httptest.NewRecorder()
	}

	start := make(chan struct{})
	var wg sync.WaitGroup
	for i := range reqs {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			<-start
			handler.ScheduleItem(recs[i], reqs[i])
		}(i)
	}
	close(start)
	wg.Wait()

	for i, rec := range recs {
		if rec.Code != http.StatusOK {
			t.Fatalf("user %d schedule status = %d, body %s", userIDs[i], rec.Code, rec.Body.String())
		}
	}

	var stored string
	if err := tdb.QueryRow("SELECT calendar_data FROM items WHERE id = ?", itemID).Scan(&stored); err != nil {
		t.Fatalf("read back: %v", err)
	}
	var entries []models.CalendarScheduleEntry
	if err := json.Unmarshal([]byte(stored), &entries); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if len(entries) != userCount {
		t.Fatalf("expected %d surviving schedules, got %d: %+v", userCount, len(entries), entries)
	}
	seen := make(map[int]bool, len(entries))
	for _, entry := range entries {
		seen[entry.UserID] = true
	}
	for _, uid := range userIDs {
		if !seen[uid] {
			t.Errorf("schedule for user %d was lost: %+v", uid, entries)
		}
	}
}

func TestItemHandler_UnscheduleItem_ConcurrentScheduleKeepsBothOutcomes(t *testing.T) {
	tdb := testutils.CreateTestDB(t, true)
	defer tdb.Close()

	handler, data := newItemHandlerWithSeed(t, tdb)
	itemID := seedScheduleableItem(t, tdb, data, 1)

	f := factory.NewTestFactory(tdb.GetDatabase())
	secondUserID, err := f.CreateUser(nil)
	if err != nil {
		t.Fatalf("create second user: %v", err)
	}
	var adminRoleID int
	if err := tdb.QueryRow(`SELECT id FROM workspace_roles WHERE name = 'Administrator'`).Scan(&adminRoleID); err != nil {
		t.Fatalf("look up Administrator role: %v", err)
	}
	if _, err := tdb.Exec(`INSERT INTO user_workspace_roles (user_id, workspace_id, role_id, granted_at) VALUES (?, ?, ?, CURRENT_TIMESTAMP)`, secondUserID, data.WorkspaceID, adminRoleID); err != nil {
		t.Fatalf("grant role to second user: %v", err)
	}

	// User 1 already has a schedule; user 2 schedules while user 1 unschedules.
	seed := []models.CalendarScheduleEntry{{UserID: data.UserID, WorkspaceID: data.WorkspaceID, ScheduledDate: "2026-04-20", CreatedAt: "2026-04-19T00:00:00Z"}}
	blob, _ := json.Marshal(seed)
	if _, err := tdb.Exec("UPDATE items SET calendar_data = ? WHERE id = ?", string(blob), itemID); err != nil {
		t.Fatalf("seed schedule: %v", err)
	}

	unscheduleReq := testutils.CreateJSONRequest(t, "DELETE", fmt.Sprintf("/api/items/%d/schedule?user_id=%d", itemID, data.UserID), nil)
	unscheduleReq.SetPathValue("id", testutils.IntToString(itemID))
	unscheduleReq = testutils.WithAuthContext(unscheduleReq, testutils.TestUserWithID(data.UserID))
	unscheduleRec := httptest.NewRecorder()

	scheduleBody := ScheduleCalendarRequest{UserID: secondUserID, WorkspaceID: data.WorkspaceID, ScheduledDate: "2026-04-21"}
	scheduleReq := testutils.CreateJSONRequest(t, "POST", fmt.Sprintf("/api/items/%d/schedule", itemID), scheduleBody)
	scheduleReq.SetPathValue("id", testutils.IntToString(itemID))
	scheduleReq = testutils.WithAuthContext(scheduleReq, testutils.TestUserWithID(secondUserID))
	scheduleRec := httptest.NewRecorder()

	start := make(chan struct{})
	var wg sync.WaitGroup
	wg.Add(2)
	go func() { defer wg.Done(); <-start; handler.UnscheduleItem(unscheduleRec, unscheduleReq) }()
	go func() { defer wg.Done(); <-start; handler.ScheduleItem(scheduleRec, scheduleReq) }()
	close(start)
	wg.Wait()

	if unscheduleRec.Code != http.StatusOK {
		t.Fatalf("unschedule status = %d, body %s", unscheduleRec.Code, unscheduleRec.Body.String())
	}
	if scheduleRec.Code != http.StatusOK {
		t.Fatalf("schedule status = %d, body %s", scheduleRec.Code, scheduleRec.Body.String())
	}

	var stored string
	if err := tdb.QueryRow("SELECT calendar_data FROM items WHERE id = ?", itemID).Scan(&stored); err != nil {
		t.Fatalf("read back: %v", err)
	}
	var entries []models.CalendarScheduleEntry
	if err := json.Unmarshal([]byte(stored), &entries); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if len(entries) != 1 || entries[0].UserID != secondUserID {
		t.Fatalf("expected only user %d's schedule, got %+v", secondUserID, entries)
	}
}

func TestItemHandler_GetScheduledItems_Unauthenticated(t *testing.T) {
	tdb := testutils.CreateTestDB(t, true)
	defer tdb.Close()

	handler, _ := newItemHandlerWithSeed(t, tdb)

	req := testutils.CreateJSONRequest(t, "GET", "/api/items/scheduled", nil)
	rr := testutils.ExecuteRequest(t, handler.GetScheduledItems, req)

	rr.AssertStatusCode(http.StatusUnauthorized)
}
