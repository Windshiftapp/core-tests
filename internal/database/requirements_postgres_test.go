//go:build test

package database_test

import (
	"testing"

	"windshift/internal/testutils"
)

func TestFreshPostgresSchemaIncludesRequirementsTables(t *testing.T) {
	if !testutils.IsPostgres() {
		t.Skip("postgres-specific schema test")
	}
	tdb := testutils.CreateTestDB(t, true)
	t.Cleanup(func() { _ = tdb.Close() })
	db := tdb.GetDatabase()

	for _, table := range []string{"requirements", "requirement_sequences", "requirement_history"} {
		var count int
		err := db.QueryRow(`
			SELECT COUNT(*) FROM information_schema.tables
			WHERE table_schema = 'public' AND table_name = ?
		`, table).Scan(&count)
		if err != nil {
			t.Fatal(err)
		}
		if count != 1 {
			t.Fatalf("table %q is missing", table)
		}
	}

	var indexCount int
	if err := db.QueryRow(`
		SELECT COUNT(*) FROM pg_indexes
		WHERE schemaname = 'public' AND indexname = 'idx_pages_id_workspace_id'
	`).Scan(&indexCount); err != nil {
		t.Fatal(err)
	}
	if indexCount != 1 {
		t.Fatal("idx_pages_id_workspace_id is missing")
	}

	for _, version := range []string{
		"20260915_requirements",
		"20261214_requirement_demotion",
	} {
		var migrationCount int
		if err := db.QueryRow(`
			SELECT COUNT(*) FROM schema_migrations WHERE version = ?
		`, version).Scan(&migrationCount); err != nil {
			t.Fatal(err)
		}
		if migrationCount != 1 {
			t.Fatalf("migration %q was not applied", version)
		}
	}

}
