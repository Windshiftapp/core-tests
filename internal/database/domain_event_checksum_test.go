//go:build test

package database

import (
	"strings"
	"testing"
)

func findMigration(t *testing.T, version string) Migration {
	t.Helper()
	for _, migration := range Catalog {
		if migration.Version == version {
			return migration
		}
	}
	t.Fatalf("%s missing from catalog", version)
	return Migration{}
}

// TestDomainEventEngineSchemaCarriesClaimableIndex guards the fresh-install
// invariant (TestSchema_CatalogIsUpgradeOnly): schema/*.sql must cover every
// catalog migration's effect. The claimable-delivery index lives in the base
// schema, so 20261127_domain_event_claimable_index only upgrades existing
// databases.
func TestDomainEventEngineSchemaCarriesClaimableIndex(t *testing.T) {
	migration := findMigration(t, "20260827_domain_event_engine")
	for driver, body := range map[string]string{
		driverSQLite:   migration.SQLite,
		driverPostgres: migration.Postgres,
	} {
		if !strings.Contains(body, "idx_domain_event_deliveries_claimable") {
			t.Fatalf("%s body is missing the claimable-delivery index", driver)
		}
	}
}

// TestDomainEventEngineMigrationAcceptsPriorChecksum proves databases stamped
// with the pre-index body (what live installs stored) start and are restamped
// instead of failing the checksum guard. The canonical schema gained the index
// in place, which changed this already-applied migration's checksum.
func TestDomainEventEngineMigrationAcceptsPriorChecksum(t *testing.T) {
	migration := findMigration(t, "20260827_domain_event_engine")
	if !migration.ReconcileChecksum {
		t.Fatal("domain event migration does not reconcile its checksum")
	}
	// sha256 of schema/events.sql before the claimable index was added; the
	// Postgres body's prior checksum is
	// 67771082e2ec69e61ba628c1b57baf1ab3661ed6820f2f09642c959357bcdbb6.
	const priorSQLiteChecksum = "fea0bf6fcbf50b5d2e34ac3ae5b43fe1a491d3423924743f4b8a35997751e868"

	db := openTestDB(t)
	if _, err := db.Exec(
		`INSERT INTO schema_migrations(version, name, checksum) VALUES(?, ?, ?)`,
		migration.Version, migration.Name, priorSQLiteChecksum,
	); err != nil {
		t.Fatalf("seed prior checksum: %v", err)
	}
	if err := runPendingMigrations(db, []Migration{migration}); err != nil {
		t.Fatalf("run with prior checksum: %v", err)
	}
	var checksum string
	if err := db.QueryRow(
		`SELECT checksum FROM schema_migrations WHERE version = ?`, migration.Version,
	).Scan(&checksum); err != nil {
		t.Fatalf("load checksum: %v", err)
	}
	if checksum != migration.checksum(driverSQLite) {
		t.Fatalf("checksum = %q, want restamped %q", checksum, migration.checksum(driverSQLite))
	}
}
