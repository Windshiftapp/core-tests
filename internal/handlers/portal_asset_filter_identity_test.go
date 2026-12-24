//go:build test

package handlers

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"windshift/internal/auth"
	"windshift/internal/blobstore"
	"windshift/internal/testutils"
)

// TestPortalAssetFilterIdentityResolvesLinkedInternalCustomer covers the
// shared CQL identity: an internal session linked to a portal customer must
// resolve that customer for asset filters, the same way the picker does, even
// though request attribution uses getAuthFromContext.
func TestPortalAssetFilterIdentityResolvesLinkedInternalCustomer(t *testing.T) {
	tdb := testutils.CreateTestDB(t, true)
	t.Cleanup(func() { tdb.Close() })
	db := tdb.GetDatabase()

	insertID := func(label, query string, args ...interface{}) int {
		t.Helper()
		var id int
		if err := db.QueryRowWrite(query, args...).Scan(&id); err != nil {
			t.Fatalf("insert %s: %v", label, err)
		}
		return id
	}

	userID := insertID("user", `
		INSERT INTO users (email, username, first_name, last_name, is_active)
		VALUES ('linked@example.test', 'linked', 'Linked', 'User', true) RETURNING id
	`)
	channelID := insertID("channel", `
		INSERT INTO channels (name, type, direction, status, config)
		VALUES ('Linked portal', 'portal', 'inbound', 'enabled', '{}') RETURNING id
	`)
	customerID := insertID("portal customer", `
		INSERT INTO portal_customers (name, email, user_id, created_via)
		VALUES ('Linked customer', 'linked@example.test', ?, 'magic-link') RETURNING id
	`, userID)

	sessionManager := auth.NewSessionManagerWithValidationCacheTTL(db, false, false, nil, "linked-identity-secret", "strict", auth.DefaultSessionValidationCacheTTL)
	handler := NewPortalHandler(db, sessionManager, nil, nil, blobstore.Disabled())

	session, err := sessionManager.CreateSession(userID, "192.0.2.1:1234", "test-agent", false)
	if err != nil {
		t.Fatalf("CreateSession: %v", err)
	}
	encoded, err := sessionManager.EncodeSessionCookieValue(session.Token)
	if err != nil {
		t.Fatalf("EncodeSessionCookieValue: %v", err)
	}

	request := httptest.NewRequest(http.MethodGet, "/api/portal/linked/assets/search", nil)
	request.RemoteAddr = "192.0.2.1"
	request.AddCookie(&http.Cookie{Name: auth.SessionCookieName, Value: encoded})

	gotCustomer, _ := handler.portalAssetFilterIdentity(context.Background(), request, channelID)
	if gotCustomer == nil {
		t.Fatal("linked portal customer was not resolved for an internal session")
	}
	if *gotCustomer != customerID {
		t.Fatalf("customer id = %d, want %d", *gotCustomer, customerID)
	}
}
