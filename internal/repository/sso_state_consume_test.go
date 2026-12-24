//go:build test

package repository

import (
	"database/sql"
	"errors"
	"sync"
	"testing"
	"time"

	"windshift/internal/sso"
	"windshift/internal/testutils"
)

func TestSSOStateConsumeIsProviderBoundAndSingleUse(t *testing.T) {
	t.Parallel()
	tdb := testutils.CreateTestDB(t, true)
	defer tdb.Close()
	store := sso.NewProviderStore(tdb.Database)
	p := &sso.SSOProvider{Slug: "github", Name: "GitHub", ProviderType: sso.ProviderTypeGitHub}
	if err := store.Create(p); err != nil {
		t.Fatal(err)
	}
	r := NewSSOStateRepository(tdb.Database)
	now := time.Date(2100, 1, 1, 12, 0, 0, 0, time.UTC)
	if err := r.StoreOIDC(p.ID, "state", "verifier", "/items", true, now.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	if _, err := r.Consume("state", p.ID+1, now); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("wrong provider error = %v", err)
	}
	start := make(chan struct{})
	results := make(chan error, 2)
	var wg sync.WaitGroup
	for range 2 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			token, err := r.Consume("state", p.ID, now)
			if err == nil && (token.Nonce != "verifier" || token.RedirectURI != "/items" || !token.RememberMe) {
				err = errors.New("incorrect state metadata")
			}
			results <- err
		}()
	}
	close(start)
	wg.Wait()
	close(results)
	success, missing := 0, 0
	for err := range results {
		if err == nil {
			success++
		} else if errors.Is(err, sql.ErrNoRows) {
			missing++
		} else {
			t.Fatal(err)
		}
	}
	if success != 1 || missing != 1 {
		t.Fatalf("consume results: success=%d missing=%d", success, missing)
	}
	if _, err := r.GetValid("state", p.ID, now); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("consumed state still exists: %v", err)
	}
	if err := r.StoreOIDC(p.ID, "expired", "verifier", "/", false, now); err != nil {
		t.Fatal(err)
	}
	if _, err := r.Consume("expired", p.ID, now); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("expired state error = %v", err)
	}
}

func TestSAMLStateConsumeReturnsRequestIDOnlyOnce(t *testing.T) {
	t.Parallel()
	db := testutils.CreateTestDB(t, true)
	defer db.Close()
	p := &sso.SSOProvider{Slug: "saml", Name: "SAML", ProviderType: sso.ProviderTypeSAML}
	if err := sso.NewProviderStore(db.Database).Create(p); err != nil {
		t.Fatal(err)
	}
	r := NewSSOStateRepository(db.Database)
	now := time.Now().UTC()
	if err := r.Store(p.ID, "relay", "request-id", "/items", true, now.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	token, err := r.Consume("relay", p.ID, now)
	if err != nil || token.RequestID != "request-id" || token.RedirectURI != "/items" || !token.RememberMe {
		t.Fatalf("consumed SAML state = %+v, err = %v", token, err)
	}
	if _, err := r.Consume("relay", p.ID, now); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("reused SAML state error = %v, want sql.ErrNoRows", err)
	}
}

func TestSAMLAssertionClaimIsAtomicProviderScopedAndExpires(t *testing.T) {
	t.Parallel()
	db := testutils.CreateTestDB(t, true)
	defer db.Close()
	store := sso.NewProviderStore(db.Database)
	provider := func(slug string) int {
		t.Helper()
		p := &sso.SSOProvider{Slug: slug, Name: slug, ProviderType: sso.ProviderTypeSAML}
		if err := store.Create(p); err != nil {
			t.Fatal(err)
		}
		return p.ID
	}
	one, two := provider("one"), provider("two")
	now := time.Date(2030, 1, 1, 12, 0, 0, 0, time.UTC)
	expires := now.Add(time.Minute)
	start := make(chan struct{})
	type result struct {
		claimed bool
		err     error
	}
	results := make(chan result, 2)
	for range 2 {
		go func() {
			<-start
			ok, err := NewSSOStateRepository(db.Database).ClaimSAMLAssertion(one, "same", expires, now)
			results <- result{ok, err}
		}()
	}
	close(start)
	a, b := <-results, <-results
	if a.err != nil || b.err != nil || a.claimed == b.claimed {
		t.Fatalf("expected exactly one successful claim, got %+v and %+v", a, b)
	}
	r := NewSSOStateRepository(db.Database)
	if ok, err := r.ClaimSAMLAssertion(two, "same", expires, now); err != nil || !ok {
		t.Fatalf("other provider claim = %t, err = %v", ok, err)
	}
	if ok, err := r.ClaimSAMLAssertion(one, "expired", expires, expires); err != nil || ok {
		t.Fatalf("expired claim = %t, err = %v", ok, err)
	}
	if ok, err := r.ClaimSAMLAssertion(one, "same", expires.Add(time.Minute), expires.Add(time.Second)); err != nil || !ok {
		t.Fatalf("new claim after expiry = %t, err = %v", ok, err)
	}
}
