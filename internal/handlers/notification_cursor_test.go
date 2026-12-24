//go:build test

package handlers

import (
	"context"
	"slices"
	"testing"
	"time"

	"windshift/internal/models"
	"windshift/internal/repository"
	"windshift/internal/services"
	"windshift/internal/testutils"
)

func TestListVisibleNotificationsCursorPagesWithLookahead(t *testing.T) {
	t.Parallel()
	tdb := testutils.CreateTestDB(t, true)
	t.Cleanup(func() { _ = tdb.Close() })
	tdb.SeedTestData(t)
	db := tdb.GetDatabase()

	permissions, err := services.NewPermissionService(db, services.DefaultPermissionCacheConfig())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = permissions.Close() })
	manager, err := NewNotificationManager(db, DefaultNotificationManagerConfig())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(manager.Stop)
	handler := NewNotificationHandler(manager, nil, permissions)

	if _, err := db.Exec(`INSERT INTO users (id, email, username, first_name, last_name, is_active) VALUES (2, 'other@example.test', 'other', 'Other', 'User', true)`); err != nil {
		t.Fatal(err)
	}
	hiddenSourceID := 4242
	now := time.Now().UTC()
	base := now.Add(-2 * time.Hour)
	items := []models.Notification{
		{UserID: 1, Title: "A", Timestamp: base.Add(5 * time.Minute), AuthorizationScope: models.NotificationScopeSystem},
		{UserID: 1, Title: "hidden", Timestamp: base.Add(5 * time.Minute), AuthorizationScope: models.NotificationScopeAsset, SourceType: "asset", SourceID: &hiddenSourceID},
		{UserID: 1, Title: "B", Timestamp: base.Add(4 * time.Minute), AuthorizationScope: models.NotificationScopeSystem},
		{UserID: 1, Title: "C", Timestamp: base.Add(4 * time.Minute), AuthorizationScope: models.NotificationScopeSystem},
		{UserID: 1, Title: "hidden2", Timestamp: base.Add(3 * time.Minute), AuthorizationScope: models.NotificationScopeAsset, SourceType: "asset", SourceID: &hiddenSourceID},
		{UserID: 1, Title: "D", Timestamp: base.Add(2 * time.Minute), AuthorizationScope: models.NotificationScopeSystem},
		{UserID: 1, Title: "expired", Timestamp: base.Add(-notificationTrayRetention - time.Hour), AuthorizationScope: models.NotificationScopeSystem},
		{UserID: 2, Title: "other user", Timestamp: base.Add(6 * time.Minute), AuthorizationScope: models.NotificationScopeSystem},
	}
	stored, err := manager.AddNotifications(items)
	if err != nil {
		t.Fatalf("seed notifications: %v", err)
	}
	byTitle := map[string]models.Notification{}
	for _, notification := range stored {
		byTitle[notification.Title] = notification
	}
	want := []int{
		byTitle["A"].ID,
		byTitle["C"].ID,
		byTitle["B"].ID,
		byTitle["D"].ID,
	}

	first, hasMore, err := handler.ListVisibleNotifications(context.Background(), 1, 2, time.Time{}, 0)
	if err != nil {
		t.Fatalf("first page: %v", err)
	}
	if !hasMore || len(first) != 2 {
		t.Fatalf("first page count=%d hasMore=%v", len(first), hasMore)
	}
	if first[0].ID != want[0] || first[1].ID != want[1] {
		t.Fatalf("first page IDs = %d,%d, want %d,%d", first[0].ID, first[1].ID, want[0], want[1])
	}
	last := first[len(first)-1]

	second, hasMore, err := handler.ListVisibleNotifications(context.Background(), 1, 2, last.Timestamp, last.ID)
	if err != nil {
		t.Fatalf("second page: %v", err)
	}
	if hasMore || len(second) != 2 {
		t.Fatalf("second page count=%d hasMore=%v", len(second), hasMore)
	}
	var got []int
	for _, notification := range append(first, second...) {
		got = append(got, notification.ID)
		if notification.Title == "hidden" || notification.Title == "hidden2" || notification.Title == "expired" || notification.Title == "other user" {
			t.Fatalf("invisible notification leaked: %+v", notification)
		}
	}
	if !slices.Equal(got, want) {
		t.Fatalf("visible IDs = %v, want %v", got, want)
	}

	// Exactly one page of visible rows reports no more without an empty call.
	exact, exactMore, err := handler.ListVisibleNotifications(context.Background(), 1, 4, time.Time{}, 0)
	if err != nil || exactMore || len(exact) != 4 {
		t.Fatalf("exact page: len=%d hasMore=%v err=%v", len(exact), exactMore, err)
	}
}

func TestListVisibleNotificationsReleasesReadConnectionBeforeAuthorization(t *testing.T) {
	t.Parallel()
	tdb := testutils.CreateTestDBWithReadConns(t, true, 1)
	t.Cleanup(func() { _ = tdb.Close() })
	tdb.SeedTestData(t)
	db := tdb.GetDatabase()
	insertID := func(label, query string, args ...any) int {
		t.Helper()
		var id int
		if err := db.QueryRowWrite(query, args...).Scan(&id); err != nil {
			t.Fatalf("insert %s: %v", label, err)
		}
		return id
	}
	keeperID := insertID("keeper", `INSERT INTO users (email, username, first_name, last_name, is_active) VALUES ('cursor-keeper@example.test', 'cursor-keeper', 'Cursor', 'Keeper', true) RETURNING id`)
	setID := insertID("asset set", `INSERT INTO asset_management_sets (name, created_by) VALUES ('Cursor notification assets', ?) RETURNING id`, keeperID)
	typeID := insertID("asset type", `INSERT INTO asset_types (set_id, name) VALUES (?, 'Server') RETURNING id`, setID)
	assetID := insertID("asset", `INSERT INTO assets (set_id, asset_type_id, title, created_by) VALUES (?, ?, 'Cursor server', ?) RETURNING id`, setID, typeID, keeperID)
	viewerRoleID := insertID("viewer role", `SELECT id FROM asset_roles WHERE name = 'Viewer'`)
	if _, err := db.Exec(`INSERT INTO user_asset_set_roles (user_id, set_id, role_id, granted_by) VALUES (1, ?, ?, ?)`, setID, viewerRoleID, keeperID); err != nil {
		t.Fatalf("grant asset view: %v", err)
	}
	permissions, err := services.NewPermissionService(db, services.DefaultPermissionCacheConfig())
	if err != nil {
		t.Fatalf("create permission service: %v", err)
	}
	t.Cleanup(func() { _ = permissions.Close() })
	manager, err := NewNotificationManager(db, DefaultNotificationManagerConfig())
	if err != nil {
		t.Fatalf("create notification manager: %v", err)
	}
	t.Cleanup(manager.Stop)
	handler := NewNotificationHandler(manager, nil, permissions)
	handler.SetNotificationAuthorizer(services.NewNotificationAuthorizer(
		db,
		permissions,
		services.NewAssetPermissionService(repository.NewAssetRepository(db), permissions),
	))
	if _, err := manager.AddNotifications([]models.Notification{
		{UserID: 1, Title: "asset", Timestamp: time.Now().UTC().Add(-time.Hour), AuthorizationScope: models.NotificationScopeAsset, SourceType: "asset", SourceID: &assetID},
		{UserID: 1, Title: "system", Timestamp: time.Now().UTC().Add(-2 * time.Hour), AuthorizationScope: models.NotificationScopeSystem},
	}); err != nil {
		t.Fatalf("seed notifications: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	got, hasMore, err := handler.ListVisibleNotifications(ctx, 1, 10, time.Time{}, 0)
	if err != nil {
		t.Fatalf("list visible notifications: %v", err)
	}
	if hasMore || len(got) != 2 || got[0].Title != "asset" || got[1].Title != "system" {
		t.Fatalf("visible notifications = %+v, hasMore=%v", got, hasMore)
	}
}

func TestListVisibleNotificationsSQLiteDefaultTimestampCursor(t *testing.T) {
	t.Parallel()
	if testutils.IsPostgres() {
		t.Skip("schema CURRENT_TIMESTAMP cursor text format is SQLite-specific")
	}
	tdb := testutils.CreateTestDB(t, true)
	t.Cleanup(func() { _ = tdb.Close() })
	tdb.SeedTestData(t)
	db := tdb.GetDatabase()
	if _, err := db.Exec(`INSERT INTO notifications (user_id, title, message, authorization_scope) VALUES
		(1, 'low', 'body', 'system'),
		(1, 'high', 'body', 'system')`); err != nil {
		t.Fatalf("seed notifications: %v", err)
	}
	var lowID, highID int
	if err := db.QueryRow(`SELECT id FROM notifications WHERE title = 'low'`).Scan(&lowID); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(`SELECT id FROM notifications WHERE title = 'high'`).Scan(&highID); err != nil {
		t.Fatal(err)
	}
	manager, err := NewNotificationManager(db, DefaultNotificationManagerConfig())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(manager.Stop)
	handler := NewNotificationHandler(manager, nil)
	first, hasMore, err := handler.ListVisibleNotifications(context.Background(), 1, 1, time.Time{}, 0)
	if err != nil {
		t.Fatalf("first page: %v", err)
	}
	if !hasMore || len(first) != 1 || first[0].ID != highID {
		t.Fatalf("first page = %+v, hasMore=%v, want id %d", first, hasMore, highID)
	}
	last := first[0]
	second, hasMore, err := handler.ListVisibleNotifications(context.Background(), 1, 1, last.Timestamp, last.ID)
	if err != nil {
		t.Fatalf("second page: %v", err)
	}
	if hasMore || len(second) != 1 || second[0].ID != lowID {
		t.Fatalf("second page = %+v, hasMore=%v, want only id %d", second, hasMore, lowID)
	}
}

func TestListVisibleNotificationsReturnsSentAt(t *testing.T) {
	t.Parallel()
	tdb := testutils.CreateTestDB(t, true)
	t.Cleanup(func() { _ = tdb.Close() })
	tdb.SeedTestData(t)
	db := tdb.GetDatabase()
	sentAt := time.Now().UTC().Add(-time.Hour).Truncate(time.Second)
	if _, err := db.Exec(`
		INSERT INTO notifications (user_id, title, message, timestamp, sent_at, authorization_scope)
		VALUES (1, 'sent', 'body', ?, ?, 'system')
	`, sentAt, sentAt); err != nil {
		t.Fatalf("seed notification: %v", err)
	}
	manager, err := NewNotificationManager(db, DefaultNotificationManagerConfig())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(manager.Stop)
	handler := NewNotificationHandler(manager, nil)
	got, _, err := handler.ListVisibleNotifications(context.Background(), 1, 10, time.Time{}, 0)
	if err != nil {
		t.Fatalf("list visible notifications: %v", err)
	}
	if len(got) != 1 || got[0].SentAt == nil || !got[0].SentAt.Equal(sentAt) {
		t.Fatalf("notifications = %+v, want sent_at %s", got, sentAt)
	}
}

func TestListVisibleNotificationsMixedSQLiteTimestampOrder(t *testing.T) {
	t.Parallel()
	tdb := testutils.CreateSQLiteTestDB(t, true)
	t.Cleanup(func() { _ = tdb.Close() })
	tdb.SeedTestData(t)
	db := tdb.GetDatabase()
	manager, err := NewNotificationManager(db, DefaultNotificationManagerConfig())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(manager.Stop)
	handler := NewNotificationHandler(manager, nil)
	base := time.Now().UTC().Add(-time.Hour).Truncate(time.Second)
	stored, err := manager.AddNotifications([]models.Notification{
		{UserID: 1, Title: "same instant", Timestamp: base, AuthorizationScope: models.NotificationScopeSystem},
		{UserID: 1, Title: "one nanosecond later", Timestamp: base.Add(time.Nanosecond), AuthorizationScope: models.NotificationScopeSystem},
	})
	if err != nil {
		t.Fatal(err)
	}
	// datetime() produces the same offset-free text as the schema's CURRENT_TIMESTAMP default.
	highID := testutils.InsertID(t, db, `INSERT INTO notifications (user_id, title, message, authorization_scope, timestamp)
		VALUES (1, 'same instant, higher ID', 'body', 'system', datetime(?))`, base)
	want := []int{stored[1].ID, highID, stored[0].ID}
	var last models.Notification
	for i, id := range want {
		page, more, err := handler.ListVisibleNotifications(t.Context(), 1, 1, last.Timestamp, last.ID)
		if err != nil {
			t.Fatal(err)
		}
		if len(page) != 1 || page[0].ID != id || more != (i+1 < len(want)) {
			t.Fatalf("page %d: got %+v, has_more=%v; want id %d, has_more=%v", i+1, page, more, id, i+1 < len(want))
		}
		last = page[0]
	}
}

func TestListVisibleNotificationsCursorKeepsWholeSecondTies(t *testing.T) {
	t.Parallel()
	tdb := testutils.CreateTestDB(t, true)
	t.Cleanup(func() { _ = tdb.Close() })
	tdb.SeedTestData(t)
	db := tdb.GetDatabase()
	manager, err := NewNotificationManager(db, DefaultNotificationManagerConfig())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(manager.Stop)
	base := time.Now().UTC().Add(-time.Hour).Truncate(time.Second)
	stored, err := manager.AddNotifications([]models.Notification{
		{UserID: 1, Title: "low", Timestamp: base, AuthorizationScope: models.NotificationScopeSystem},
		{UserID: 1, Title: "high", Timestamp: base, AuthorizationScope: models.NotificationScopeSystem},
	})
	if err != nil {
		t.Fatalf("seed notifications: %v", err)
	}
	handler := NewNotificationHandler(manager, nil)
	first, hasMore, err := handler.ListVisibleNotifications(context.Background(), 1, 1, time.Time{}, 0)
	if err != nil {
		t.Fatalf("first page: %v", err)
	}
	if !hasMore || len(first) != 1 || first[0].ID != stored[1].ID {
		t.Fatalf("first page = %+v, hasMore=%v, want id %d", first, hasMore, stored[1].ID)
	}
	last := first[0]
	second, hasMore, err := handler.ListVisibleNotifications(context.Background(), 1, 1, last.Timestamp, last.ID)
	if err != nil {
		t.Fatalf("second page: %v", err)
	}
	if hasMore || len(second) != 1 || second[0].ID != stored[0].ID {
		t.Fatalf("second page = %+v, hasMore=%v, want only id %d", second, hasMore, stored[0].ID)
	}
}
