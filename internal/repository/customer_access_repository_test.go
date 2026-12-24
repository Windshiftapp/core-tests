//go:build test

package repository

import (
	"context"
	"database/sql"
	"errors"
	"reflect"
	"testing"
	"time"

	"windshift/internal/models"
	"windshift/internal/sso"
	"windshift/internal/testutils"
)

func TestCustomerGitHubProvisioningNeverCreatesBackendAccounts(t *testing.T) {
	db := testutils.CreateTestDB(t, true)
	defer db.Close()
	ctx := context.Background()
	var org, other int
	if err := db.QueryRowWrite(`INSERT INTO customer_organisations (name) VALUES ('Customers') RETURNING id`).Scan(&org); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRowWrite(`INSERT INTO customer_organisations (name) VALUES ('Other') RETURNING id`).Scan(&other); err != nil {
		t.Fatal(err)
	}
	p := &sso.SSOProvider{Slug: "customers", Name: "Customers", ProviderType: sso.ProviderTypeGitHub, AccountType: "customer", CustomerOrganisationID: &org}
	if err := sso.NewProviderStore(db.Database).Create(p); err != nil {
		t.Fatal(err)
	}
	repo := NewCustomerAccessRepository(db.Database)
	var users, sessions int
	if err := db.QueryRow(`SELECT COUNT(*) FROM users`).Scan(&users); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(`SELECT COUNT(*) FROM user_sessions`).Scan(&sessions); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.GitHubCustomer(ctx, p.ID, "42", "customer@example.com", "Customer", &org, false); !errors.Is(err, ErrCustomerAccessDenied) {
		t.Fatalf("signup disabled: %v", err)
	}
	id, err := repo.GitHubCustomer(ctx, p.ID, "42", "customer@example.com", "Customer", &org, true)
	if err != nil {
		t.Fatal(err)
	}
	again, err := repo.GitHubCustomer(ctx, p.ID, "42", "changed@example.com", "Changed", &org, false)
	if err != nil || again != id {
		t.Fatalf("stable identity: id=%d err=%v", again, err)
	}
	var actualOrg int
	var via, email string
	if err := db.QueryRow(`SELECT customer_organisation_id,created_via,email FROM portal_customers WHERE id = ?`, id).Scan(&actualOrg, &via, &email); err != nil {
		t.Fatal(err)
	}
	if actualOrg != org || via != "github" || email != "customer@example.com" {
		t.Fatalf("customer: org=%d via=%q email=%q", actualOrg, via, email)
	}
	if _, err := repo.GitHubCustomer(ctx, p.ID, "99", "customer@example.com", "Customer", &other, true); !errors.Is(err, ErrCustomerAccessDenied) {
		t.Fatalf("cross-org email linking: %v", err)
	}
	if _, err := db.ExecWrite(`UPDATE portal_customers SET deactivated_at = CURRENT_TIMESTAMP WHERE id = ?`, id); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.GitHubCustomer(ctx, p.ID, "42", "customer@example.com", "Customer", &org, true); !errors.Is(err, ErrCustomerAccessDenied) {
		t.Fatalf("deactivated identity: %v", err)
	}
	for _, tc := range []struct {
		table string
		want  int
	}{{"users", users}, {"user_sessions", sessions}, {"portal_customers", 1}, {"customer_external_accounts", 1}} {
		var count int
		if err := db.QueryRow(`SELECT COUNT(*) FROM ` + tc.table).Scan(&count); err != nil {
			t.Fatal(err)
		}
		if count != tc.want {
			t.Fatalf("%s count=%d want=%d", tc.table, count, tc.want)
		}
	}
}

func TestCustomerResourcePolicyUsesCurrentOrganisationAndFailsClosed(t *testing.T) {
	db := testutils.CreateTestDB(t, true)
	defer db.Close()
	ctx := context.Background()
	var org, id int
	if err := db.QueryRowWrite(`INSERT INTO customer_organisations (name) VALUES ('Customers') RETURNING id`).Scan(&org); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRowWrite(`INSERT INTO portal_customers (name,email,customer_organisation_id) VALUES ('Customer','customer@example.com',?) RETURNING id`, org).Scan(&id); err != nil {
		t.Fatal(err)
	}
	repo := NewCustomerAccessRepository(db.Database)
	surface := models.CustomerSurface{Kind: "board", ID: 1}
	policy, err := repo.Policy(ctx, surface.Kind, surface.ID)
	if err != nil || !reflect.DeepEqual(policy, models.CustomerAccessPolicy{Mode: "public", OrganisationIDs: []int{}}) {
		t.Fatalf("default policy=%+v err=%v", policy, err)
	}
	if err := repo.SavePolicy(ctx, surface, models.CustomerAccessPolicy{Mode: "organisations", OrganisationIDs: []int{org, org}}); err != nil {
		t.Fatal(err)
	}
	policy, err = repo.Policy(ctx, surface.Kind, surface.ID)
	if err != nil || !reflect.DeepEqual(policy.OrganisationIDs, []int{org}) {
		t.Fatalf("deduplicated=%+v err=%v", policy, err)
	}
	allowed, err := repo.Allowed(ctx, surface, id)
	if err != nil || !allowed {
		t.Fatalf("member allowed=%v err=%v", allowed, err)
	}
	if _, err := db.ExecWrite(`UPDATE portal_customers SET customer_organisation_id = NULL WHERE id = ?`, id); err != nil {
		t.Fatal(err)
	}
	allowed, err = repo.Allowed(ctx, surface, id)
	if err != nil || allowed {
		t.Fatalf("removed member allowed=%v err=%v", allowed, err)
	}
	if err := repo.SavePolicy(ctx, surface, models.CustomerAccessPolicy{Mode: "organisations"}); err != nil {
		t.Fatal(err)
	}
	allowed, err = repo.Allowed(ctx, surface, id)
	if err != nil || allowed {
		t.Fatalf("empty allowlist allowed=%v err=%v", allowed, err)
	}
}

func TestCustomerResourceCredentialsAreHashedBoundSingleUseAndExpire(t *testing.T) {
	db := testutils.CreateTestDB(t, true)
	defer db.Close()
	ctx := context.Background()
	var id int
	if err := db.QueryRowWrite(`INSERT INTO portal_customers (name,email) VALUES ('Customer','customer@example.com') RETURNING id`).Scan(&id); err != nil {
		t.Fatal(err)
	}
	repo := NewCustomerAccessRepository(db.Database)
	now := time.Date(2100, 1, 1, 0, 0, 0, 0, time.UTC)
	surface := models.CustomerSurface{Kind: "board", ID: 1}
	if err := repo.StoreSession(ctx, "secret-session", surface, id, now.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	if err := repo.StoreToken(ctx, "secret-token", "magic", surface, &id, now.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	var stored string
	if err := db.QueryRow(`SELECT token FROM customer_resource_sessions`).Scan(&stored); err != nil {
		t.Fatal(err)
	}
	if stored == "secret-session" || len(stored) != 64 {
		t.Fatalf("session hash=%q", stored)
	}
	if err := db.QueryRow(`SELECT token FROM customer_resource_tokens`).Scan(&stored); err != nil {
		t.Fatal(err)
	}
	if stored == "secret-token" || len(stored) != 64 {
		t.Fatalf("token hash=%q", stored)
	}
	for _, wrong := range []models.CustomerSurface{{Kind: "board", ID: 2}, {Kind: "portal", ID: 1}} {
		if _, err := repo.SessionCustomer(ctx, "secret-session", wrong, now); !errors.Is(err, sql.ErrNoRows) {
			t.Fatalf("wrong session resource: %v", err)
		}
		if _, err := repo.ConsumeToken(ctx, "secret-token", "magic", wrong, now); !errors.Is(err, sql.ErrNoRows) {
			t.Fatalf("wrong token resource: %v", err)
		}
	}
	if _, err := repo.ConsumeToken(ctx, "secret-token", "passkey", surface, now); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("wrong purpose: %v", err)
	}
	got, err := repo.ConsumeToken(ctx, "secret-token", "magic", surface, now)
	if err != nil || got != id {
		t.Fatalf("redeem id=%d err=%v", got, err)
	}
	if _, err := repo.ConsumeToken(ctx, "secret-token", "magic", surface, now); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("replay: %v", err)
	}
	if _, err := repo.SessionCustomer(ctx, "secret-session", surface, now.Add(time.Minute)); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("expired session: %v", err)
	}
	if err := repo.CleanupExpired(ctx, now.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	var count int
	if err := db.QueryRow(`SELECT COUNT(*) FROM customer_resource_sessions`).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 0 {
		t.Fatalf("expired sessions retained=%d", count)
	}
	if err := repo.StoreSession(ctx, "revoked-session", surface, id, now.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if err := repo.StoreToken(ctx, "revoked-token", "magic", surface, &id, now.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if err := repo.RevokeCustomerCredentials(ctx, id); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.SessionCustomer(ctx, "revoked-session", surface, now); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("revoked session=%v", err)
	}
	if _, err := repo.ConsumeToken(ctx, "revoked-token", "magic", surface, now); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("revoked token=%v", err)
	}
}

func TestCustomerBoardPasskeyChallengesCannotBeUsedAsPortalChallenges(t *testing.T) {
	db := testutils.CreateTestDB(t, true)
	defer db.Close()
	ctx := context.Background()
	repo := NewCustomerAccessRepository(db.Database)
	now := time.Date(2100, 1, 1, 0, 0, 0, 0, time.UTC)
	surface := models.CustomerSurface{Kind: "board", ID: 1}
	if err := repo.StoreChallenge(ctx, "board-challenge", surface, `{"challenge":"secret"}`, now.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	var count int
	if err := db.QueryRow(`SELECT COUNT(*) FROM portal_webauthn_sessions`).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 0 {
		t.Fatalf("board challenge created %d portal challenges", count)
	}
	for _, other := range []models.CustomerSurface{{Kind: "portal", ID: 1}, {Kind: "board", ID: 2}} {
		if _, err := repo.ConsumeChallenge(ctx, "board-challenge", other, now); !errors.Is(err, sql.ErrNoRows) {
			t.Fatalf("cross-resource challenge error=%v", err)
		}
	}
	payload, err := repo.ConsumeChallenge(ctx, "board-challenge", surface, now)
	if err != nil || payload != `{"challenge":"secret"}` {
		t.Fatalf("payload=%q err=%v", payload, err)
	}
	if _, err := repo.ConsumeChallenge(ctx, "board-challenge", surface, now); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("challenge replay=%v", err)
	}
}
