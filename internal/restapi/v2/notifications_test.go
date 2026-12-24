//go:build test

package v2

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"

	apispec "windshift/api"
	"windshift/internal/contextkeys"
	"windshift/internal/models"
)

type notificationInboxFixture struct {
	results    []models.Notification
	hasMore    bool
	limit      int
	beforeTime time.Time
	beforeID   int
	calls      int
	userID     int
}

func (f *notificationInboxFixture) ListVisibleNotifications(_ context.Context, userID, limit int, beforeTimestamp time.Time, beforeID int) ([]models.Notification, bool, error) {
	f.calls++
	f.userID = userID
	f.limit = limit
	f.beforeTime = beforeTimestamp
	f.beforeID = beforeID
	return f.results, f.hasMore, nil
}

func TestListNotificationsCursorContract(t *testing.T) {
	t.Parallel()
	timestamp := time.Date(2026, 2, 3, 4, 5, 6, 123456789, time.UTC)
	fixture := &notificationInboxFixture{
		results: []models.Notification{{ID: 19, Timestamp: timestamp}},
		hasMore: true,
	}
	req := httptest.NewRequest(http.MethodGet, "/api/v2/notifications?page_size=25", nil)
	req = req.WithContext(context.WithValue(req.Context(), contextkeys.User, &models.User{ID: 7}))
	page, err := listNotifications(fixture)(req)
	if err != nil {
		t.Fatalf("list notifications: %v", err)
	}
	if fixture.calls != 1 || fixture.userID != 7 || fixture.limit != 25 || !fixture.beforeTime.IsZero() {
		t.Fatalf("inbox args = %+v", fixture)
	}
	if !page.HasMore || len(page.Notifications) != 1 || page.NextCursor == "" {
		t.Fatalf("page = %+v", page)
	}

	cursorReq := httptest.NewRequest(http.MethodGet, "/api/v2/notifications?page_size=25&cursor="+url.QueryEscape(page.NextCursor), nil)
	cursorReq = cursorReq.WithContext(context.WithValue(cursorReq.Context(), contextkeys.User, &models.User{ID: 7}))
	fixture.results = nil
	fixture.hasMore = false
	last, err := listNotifications(fixture)(cursorReq)
	if err != nil {
		t.Fatalf("last page: %v", err)
	}
	if !fixture.beforeTime.Equal(timestamp) || fixture.beforeID != 19 {
		t.Fatalf("cursor args = timestamp %v id %d, want %v / 19", fixture.beforeTime, fixture.beforeID, timestamp)
	}
	if last.HasMore || len(last.Notifications) != 0 || last.NextCursor != "" {
		t.Fatalf("last page = %+v", last)
	}
}

func TestListNotificationsInvalidRequestContract(t *testing.T) {
	t.Parallel()
	fixture := &notificationInboxFixture{}
	for _, query := range []string{"cursor=not-a-cursor", "page_size=0", "page_size=101"} {
		req := httptest.NewRequest(http.MethodGet, "/api/v2/notifications?"+query, nil)
		req = req.WithContext(context.WithValue(req.Context(), contextkeys.User, &models.User{ID: 7}))
		_, err := listNotifications(fixture)(req)
		var apiErr *Error
		if !errors.As(err, &apiErr) || apiErr.Status != http.StatusBadRequest || apiErr.Code != "invalid_request" {
			t.Fatalf("%s: error = %v, want 400 invalid_request", query, err)
		}
	}
	if fixture.calls != 0 {
		t.Fatalf("invalid requests reached the inbox %d times", fixture.calls)
	}
	var spec struct {
		Paths map[string]struct {
			Get struct {
				Responses map[string]struct {
					Ref string `json:"$ref"`
				}
			}
		}
	}
	if err := json.Unmarshal(apispec.V2SpecJSON, &spec); err != nil {
		t.Fatal(err)
	}
	if ref := spec.Paths["/notifications"].Get.Responses["400"].Ref; ref != "#/components/responses/InvalidRequestError" {
		t.Fatalf("GET /notifications 400 response = %q, want InvalidRequestError", ref)
	}
}
