//go:build test

package database_test

import (
	"testing"

	"windshift/internal/sso"
	"windshift/internal/testutils"
)

func TestGitHubOrganizationMigrationPreservesExistingProviders(t *testing.T) {
	tdb := testutils.CreateTestDB(t, true)
	defer tdb.Close()
	store := sso.NewProviderStore(tdb.Database)
	provider := &sso.SSOProvider{Slug: "company", Name: "Company SSO", ProviderType: sso.ProviderTypeOIDC, Enabled: true, AutoProvisionUsers: true, IssuerURL: "https://idp.example.com", ClientID: "client", Scopes: "openid email profile"}
	if err := store.Create(provider); err != nil {
		t.Fatal(err)
	}
	// Reproduce the pre-GitHub schema; this migration fixture intentionally removes the new column and stamp.
	if _, err := tdb.Exec("ALTER TABLE sso_providers DROP COLUMN github_organization"); err != nil {
		t.Fatal(err)
	}
	if _, err := tdb.Exec("DELETE FROM schema_migrations WHERE version = ?", "20261113_sso_github_organization"); err != nil {
		t.Fatal(err)
	}
	if err := tdb.Initialize(); err != nil {
		t.Fatal(err)
	}
	got, err := store.GetByID(provider.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Slug != provider.Slug || got.Name != provider.Name || got.ProviderType != provider.ProviderType || got.IssuerURL != provider.IssuerURL || got.ClientID != provider.ClientID || got.Scopes != provider.Scopes || !got.Enabled || !got.AutoProvisionUsers || got.GitHubOrganization != "" {
		t.Fatalf("provider after upgrade = %#v", got)
	}
	if err := tdb.Initialize(); err != nil {
		t.Fatal(err)
	}
	var stamps int
	if err := tdb.QueryRow("SELECT COUNT(*) FROM schema_migrations WHERE version = ?", "20261113_sso_github_organization").Scan(&stamps); err != nil {
		t.Fatal(err)
	}
	if stamps != 1 {
		t.Fatalf("migration stamps = %d, want 1", stamps)
	}
}

func TestCustomerAccessMigrationPreservesInternalProviders(t *testing.T) {
	tdb := testutils.CreateTestDB(t, true)
	defer tdb.Close()
	store := sso.NewProviderStore(tdb.Database)
	p := &sso.SSOProvider{Slug: "company", Name: "Company SSO", ProviderType: sso.ProviderTypeOIDC, Enabled: true, AutoProvisionUsers: true, ClientID: "company-client"}
	if err := store.Create(p); err != nil {
		t.Fatal(err)
	}
	// Model the previous installed schema; only migration fixtures remove production columns.
	for _, statement := range []string{
		`DROP TABLE customer_resource_tokens`, `DROP TABLE customer_resource_sessions`, `DROP TABLE customer_external_accounts`, `DROP TABLE customer_resource_access`,
		`ALTER TABLE sso_providers DROP COLUMN account_type`, `ALTER TABLE sso_providers DROP COLUMN customer_organisation_id`,
		`ALTER TABLE sso_state_tokens DROP COLUMN resource_kind`, `ALTER TABLE sso_state_tokens DROP COLUMN resource_id`,
		`DELETE FROM schema_migrations WHERE version = '20261113_customer_resource_access'`,
	} {
		if _, err := tdb.Exec(statement); err != nil {
			t.Fatal(err)
		}
	}
	if err := tdb.Initialize(); err != nil {
		t.Fatal(err)
	}
	got, err := store.GetByID(p.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.AccountType != "internal" || got.CustomerOrganisationID != nil || got.ClientID != p.ClientID || !got.Enabled || !got.AutoProvisionUsers {
		t.Fatalf("migrated provider=%+v", got)
	}
	if err := tdb.Initialize(); err != nil {
		t.Fatal(err)
	}
	var stamps int
	if err := tdb.QueryRow(`SELECT COUNT(*) FROM schema_migrations WHERE version = '20261113_customer_resource_access'`).Scan(&stamps); err != nil {
		t.Fatal(err)
	}
	if stamps != 1 {
		t.Fatalf("migration stamps=%d", stamps)
	}
}
