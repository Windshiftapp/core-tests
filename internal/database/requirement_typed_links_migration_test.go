//go:build test

package database_test

import (
	"testing"

	"windshift/internal/testutils"
)

func TestRequirementTypedLinksMigration(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name     string
		custom   []string
		wantName string
	}{
		{"available", nil, "Specifies"},
		{"custom", []string{"Specifies"}, "Specifies (2)"},
		{"multiple", []string{"Specifies", "Specifies (2)", "Specifies (4)"}, "Specifies (3)"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			db := testutils.CreateTestDB(t, true)
			defer db.Close()

			// Restore RC2's link catalog at the point just before the typed-links migration.
			for _, q := range []string{
				`DELETE FROM schema_migrations WHERE version='20260916_requirement_typed_links'`,
				`DELETE FROM link_types WHERE builtin_key='specifies'`,
				`UPDATE link_types SET allowed_entity_types=NULL WHERE builtin_key='implements'`,
			} {
				if _, err := db.Exec(q); err != nil {
					t.Fatal(err)
				}
			}
			for i, name := range tc.custom {
				if _, err := db.Exec(`INSERT INTO link_types (id, name, forward_label, reverse_label, allowed_entity_types)
					VALUES (?, ?, 'custom', 'custom reverse', '["item","item"]')`, 100+i, name); err != nil {
					t.Fatal(err)
				}
				if _, err := db.Exec(`INSERT INTO item_links (link_type_id, source_type, source_id, target_type, target_id)
					VALUES (?, 'item', 1, 'item', 2)`, 100+i); err != nil {
					t.Fatal(err)
				}
			}

			for pass := 1; pass <= 2; pass++ {
				if err := db.Initialize(); err != nil {
					t.Fatalf("initialize %d: %v", pass, err)
				}
				var name string
				if err := db.QueryRow(`SELECT name FROM link_types WHERE builtin_key='specifies'
					AND is_system AND active AND allowed_entity_types='["page","page"]'`).Scan(&name); err != nil {
					t.Fatal(err)
				}
				if name != tc.wantName {
					t.Fatalf("built-in name = %q, want %q", name, tc.wantName)
				}
				if countFixtureRows(t, db, `SELECT COUNT(*) FROM link_types WHERE builtin_key='implements'
					AND allowed_entity_types='["item","item","page"]'`) != 1 {
					t.Fatal("Implements was not extended to pages")
				}
				for i, want := range tc.custom {
					var got string
					err := db.QueryRow(`SELECT lt.name FROM link_types lt JOIN item_links l ON l.link_type_id=lt.id
						WHERE lt.id=? AND lt.builtin_key IS NULL AND NOT lt.is_system
						AND lt.forward_label='custom' AND lt.reverse_label='custom reverse'
						AND lt.allowed_entity_types='["item","item"]' AND l.source_id=1 AND l.target_id=2`, 100+i).Scan(&got)
					if err != nil || got != want {
						t.Fatalf("linked custom type %d = %q, %v; want %q", 100+i, got, err, want)
					}
				}
			}
		})
	}
}

func TestRequirementTypedLinksMigrationAcceptsPreviousChecksum(t *testing.T) {
	t.Parallel()
	db := testutils.CreateTestDB(t, true)
	defer db.Close()
	const readChecksum = `SELECT checksum FROM schema_migrations WHERE version='20260916_requirement_typed_links'`
	var current string
	if err := db.QueryRow(readChecksum).Scan(&current); err != nil {
		t.Fatal(err)
	}
	previous := "493e9ca6c40a41af6a0cca01d7c71b21194b3d242ceb3e9117f9b17448afd8f4"
	if testutils.IsPostgres() {
		previous = "7191116f6a63a0debe6eeeeee8ab9f1407f1d2980bc54fb1dada5927984224d2"
	}
	if _, err := db.Exec(`UPDATE schema_migrations SET checksum=? WHERE version='20260916_requirement_typed_links'`, previous); err != nil {
		t.Fatal(err)
	}
	if err := db.Initialize(); err != nil {
		t.Fatal(err)
	}
	var got string
	if err := db.QueryRow(readChecksum).Scan(&got); err != nil || got != current || got == previous {
		t.Fatalf("checksum after upgrade = %q, %v; want %q", got, err, current)
	}
}
