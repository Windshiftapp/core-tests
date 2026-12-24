//go:build test

package repository

import (
	"context"
	"database/sql"
	"errors"
	"testing"

	"windshift/internal/models"
	"windshift/internal/testutils"
)

func TestGitHubCustomerOptionalOrganisation(t *testing.T) {
	for _, tc := range []struct {
		name        string
		existing    bool
		assigned    bool
		scoped      bool
		signup      bool
		deactivated bool
		deny        bool
	}{
		{name: "new unassigned customer", signup: true},
		{name: "signup disabled", deny: true},
		{name: "existing unassigned customer", existing: true},
		{name: "existing assigned customer is not reassigned", existing: true, assigned: true},
		{name: "new scoped customer", scoped: true, signup: true},
		{name: "existing matching customer", existing: true, assigned: true, scoped: true},
		{name: "unassigned customer denied by scoped provider", existing: true, scoped: true, signup: true, deny: true},
		{name: "deactivated customer denied", existing: true, deactivated: true, signup: true, deny: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tdb := testutils.CreateTestDB(t, true)
			t.Cleanup(func() { tdb.Close() })
			db := tdb.Database
			var orgID, providerID int
			if err := db.QueryRowWrite(`INSERT INTO customer_organisations (name) VALUES ('Acme') RETURNING id`).Scan(&orgID); err != nil {
				t.Fatal(err)
			}
			if err := db.QueryRowWrite(`INSERT INTO sso_providers (slug,name,provider_type,account_type) VALUES ('github','GitHub','github','customer') RETURNING id`).Scan(&providerID); err != nil {
				t.Fatal(err)
			}
			var existingOrg, providerOrg *int
			if tc.assigned {
				existingOrg = &orgID
			}
			if tc.scoped {
				providerOrg = &orgID
			}
			var existingID int
			if tc.existing {
				if err := db.QueryRowWrite(`INSERT INTO portal_customers (name,email,customer_organisation_id) VALUES ('Existing','customer@example.com',?) RETURNING id`, existingOrg).Scan(&existingID); err != nil {
					t.Fatal(err)
				}
				if tc.deactivated {
					if _, err := db.ExecWrite(`UPDATE portal_customers SET deactivated_at = CURRENT_TIMESTAMP WHERE id = ?`, existingID); err != nil {
						t.Fatal(err)
					}
				}
			}
			repo := NewCustomerAccessRepository(db)
			id, err := repo.GitHubCustomer(context.Background(), providerID, "github-42", "customer@example.com", "Customer", providerOrg, tc.signup)
			if tc.deny {
				if id != 0 || !errors.Is(err, ErrCustomerAccessDenied) {
					t.Fatalf("id=%d err=%v", id, err)
				}
				var links, customers int
				if err := db.QueryRow(`SELECT COUNT(*) FROM customer_external_accounts`).Scan(&links); err != nil {
					t.Fatal(err)
				}
				if err := db.QueryRow(`SELECT COUNT(*) FROM portal_customers WHERE email = 'customer@example.com'`).Scan(&customers); err != nil {
					t.Fatal(err)
				}
				wantCustomers := 0
				if tc.existing {
					wantCustomers = 1
				}
				if links != 0 || customers != wantCustomers {
					t.Fatalf("denial persisted links=%d customers=%d", links, customers)
				}
				return
			}
			if err != nil || id <= 0 {
				t.Fatalf("id=%d err=%v", id, err)
			}
			if tc.existing && id != existingID {
				t.Fatalf("id=%d want=%d", id, existingID)
			}
			var storedOrg sql.NullInt64
			var name, email, createdVia string
			if err := db.QueryRow(`SELECT name,email,customer_organisation_id,created_via FROM portal_customers WHERE id = ?`, id).Scan(&name, &email, &storedOrg, &createdVia); err != nil {
				t.Fatal(err)
			}
			wantOrg := existingOrg
			if !tc.existing {
				wantOrg = providerOrg
			}
			if storedOrg.Valid != (wantOrg != nil) || (wantOrg != nil && int(storedOrg.Int64) != *wantOrg) {
				t.Fatalf("stored organisation=%v want=%v", storedOrg, wantOrg)
			}
			if email != "customer@example.com" {
				t.Fatalf("email=%q", email)
			}
			if !tc.existing && (name != "Customer" || createdVia != models.CustomerCreatedViaGitHub) {
				t.Fatalf("name=%q created_via=%q", name, createdVia)
			}
			linkedID, err := repo.GitHubCustomer(context.Background(), providerID, "github-42", "changed@example.com", "Changed", providerOrg, false)
			if err != nil || linkedID != id {
				t.Fatalf("returning login id=%d want=%d err=%v", linkedID, id, err)
			}
			if _, err := db.ExecWrite(`UPDATE portal_customers SET deactivated_at = CURRENT_TIMESTAMP WHERE id = ?`, id); err != nil {
				t.Fatal(err)
			}
			if _, err := repo.GitHubCustomer(context.Background(), providerID, "github-42", email, name, providerOrg, true); !errors.Is(err, ErrCustomerAccessDenied) {
				t.Fatalf("deactivated linked login err=%v", err)
			}
		})
	}
}
