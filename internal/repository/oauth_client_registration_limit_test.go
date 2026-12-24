//go:build test

package repository

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"

	"windshift/internal/database"
	"windshift/internal/testutils"
)

func seedOAuthRegistrationCapacity(t *testing.T, db database.Database, count int) {
	t.Helper()
	// Repository fixtures include disabled confidential clients to verify that
	// every persisted client consumes anonymous-registration capacity.
	_, err := db.ExecWrite(`
		WITH RECURSIVE capacity(n) AS (
			SELECT 1 UNION ALL SELECT n + 1 FROM capacity WHERE n < ?
		)
		INSERT INTO oauth_clients (slug, display_name, client_id, client_type, enabled)
		SELECT 'capacity-' || n, 'Capacity fixture', 'capacity-' || n, 'confidential', false
		FROM capacity
	`, count)
	if err != nil {
		t.Fatalf("seed registration capacity: %v", err)
	}
}

func TestOAuthDynamicRegistrationCapacityAndRecovery(t *testing.T) {
	tdb := testutils.CreateTestDB(t, true)
	t.Cleanup(func() { _ = tdb.Close() })
	seedOAuthRegistrationCapacity(t, tdb.DB, 999)
	repo := NewOAuthClientRepository(tdb.DB)
	create := func(id string) error {
		return repo.CreateDynamicPublicClient(context.Background(), id, "Public client", id, `["https://client.example/callback"]`, `["items:read"]`, "")
	}
	if err := create("capacity-1"); !errors.Is(err, ErrDuplicateEntry) {
		t.Fatalf("duplicate registration error = %v, want duplicate entry", err)
	}

	if err := create("last-slot"); err != nil {
		t.Fatalf("last available slot: %v", err)
	}
	if err := create("over-capacity"); !errors.Is(err, ErrOAuthClientRegistrationCapacity) {
		t.Fatalf("full capacity error = %v, want capacity rejection", err)
	}
	var total, rejected int
	if err := tdb.QueryRow(`SELECT COUNT(*), COUNT(CASE WHEN client_id = 'over-capacity' THEN 1 END) FROM oauth_clients`).Scan(&total, &rejected); err != nil {
		t.Fatal(err)
	}
	if total != 1000 || rejected != 0 {
		t.Fatalf("persisted total/rejected = %d/%d, want 1000/0", total, rejected)
	}

	if _, err := tdb.ExecWrite(`DELETE FROM oauth_clients WHERE client_id = 'capacity-1'`); err != nil {
		t.Fatal(err)
	}
	if err := create("recovered-slot"); err != nil {
		t.Fatalf("register after deletion: %v", err)
	}
	var displayName, clientType, redirects, scopes string
	var enabled bool
	if err := tdb.QueryRow(`SELECT display_name, client_type, redirect_uris, allowed_scopes, enabled FROM oauth_clients WHERE client_id = 'recovered-slot'`).Scan(&displayName, &clientType, &redirects, &scopes, &enabled); err != nil {
		t.Fatal(err)
	}
	if displayName != "Public client" || clientType != "public" || redirects != `["https://client.example/callback"]` || scopes != `["items:read"]` || !enabled {
		t.Fatalf("recovered registration = %q, %q, %q, %q, %v", displayName, clientType, redirects, scopes, enabled)
	}
}

func TestOAuthDynamicRegistrationConcurrentLastSlot(t *testing.T) {
	tdb := testutils.CreateTestDB(t, true)
	t.Cleanup(func() { _ = tdb.Close() })
	seedOAuthRegistrationCapacity(t, tdb.DB, 999)
	const callers = 8
	start := make(chan struct{})
	results := make(chan error, callers)
	var ready sync.WaitGroup
	ready.Add(callers)
	for i := range callers {
		go func() {
			ready.Done()
			<-start
			id := fmt.Sprintf("concurrent-%d", i)
			results <- NewOAuthClientRepository(tdb.DB).CreateDynamicPublicClient(context.Background(), id, id, id, `[]`, `[]`, "")
		}()
	}
	ready.Wait()
	close(start)
	successes, denials := 0, 0
	for range callers {
		err := <-results
		switch {
		case err == nil:
			successes++
		case errors.Is(err, ErrOAuthClientRegistrationCapacity):
			denials++
		default:
			t.Errorf("unexpected concurrent registration error: %v", err)
		}
	}
	if successes != 1 || denials != callers-1 {
		t.Fatalf("successes/denials = %d/%d, want 1/%d", successes, denials, callers-1)
	}
	var count int
	if err := tdb.QueryRow(`SELECT COUNT(*) FROM oauth_clients`).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 1000 {
		t.Fatalf("persisted count = %d, want 1000", count)
	}
}

func TestOAuthDynamicRegistrationCancelledRequestDoesNotPersist(t *testing.T) {
	tdb := testutils.CreateTestDB(t, true)
	t.Cleanup(func() { _ = tdb.Close() })
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	err := NewOAuthClientRepository(tdb.DB).CreateDynamicPublicClient(ctx, "cancelled", "Cancelled", "cancelled", `[]`, `[]`, "")
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled registration error = %v, want context cancellation", err)
	}
	var count int
	if err := tdb.QueryRow(`SELECT COUNT(*) FROM oauth_clients`).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 0 {
		t.Fatalf("persisted count = %d, want 0", count)
	}
}
