//go:build test

package database_test

import (
	"testing"
	"time"

	"windshift/internal/repository"
	"windshift/internal/sso"
	"windshift/internal/testutils"
)

func TestSAMLAssertionMigrationUpgradesExistingProvider(t *testing.T) {
	t.Parallel()
	db := testutils.CreateTestDB(t, true)
	defer db.Close()
	p := &sso.SSOProvider{Slug: "saml", Name: "SAML", ProviderType: sso.ProviderTypeSAML}
	if err := sso.NewProviderStore(db.Database).Create(p); err != nil {
		t.Fatal(err)
	}
	// Restore the schema and migration ledger from before the replay guard.
	if _, err := db.Exec("DROP TABLE saml_consumed_assertions"); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("DELETE FROM schema_migrations WHERE version = ?", "20261215_saml_consumed_assertions"); err != nil {
		t.Fatal(err)
	}
	if err := db.Initialize(); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	claims := repository.NewSSOStateRepository(db.Database)
	if ok, err := claims.ClaimSAMLAssertion(p.ID, "assertion", now.Add(time.Minute), now); err != nil || !ok {
		t.Fatalf("first claim after upgrade = %t, err = %v", ok, err)
	}
	if err := db.Initialize(); err != nil {
		t.Fatal(err)
	}
	if ok, err := claims.ClaimSAMLAssertion(p.ID, "assertion", now.Add(time.Minute), now); err != nil || ok {
		t.Fatalf("replayed claim after restart = %t, err = %v", ok, err)
	}
}
