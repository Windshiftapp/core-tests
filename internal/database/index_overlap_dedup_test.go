//go:build test

package database_test

import (
	"fmt"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"windshift/internal/database"
	"windshift/internal/testutils"
)

// uniqueCoveredIndexesMigration is the catalog entry that drops explicit
// lookup indexes already backed by a unique constraint. See
// core/docs/schema-index-overlap-findings-2026-11-23.md.
const uniqueCoveredIndexesMigration = "20261202_drop_unique_covered_indexes"

// legacyOnlyUniqueIndexes are cleaned up on fresh installs only. Databases
// upgraded from the pre-0.8.5 layouts rely on them as their sole uniqueness
// guarantee, so the upgrade migration must leave them alone.
var legacyOnlyUniqueIndexes = []string{
	"uq_config_set_notification_setting_one_per_set",
	"idx_collections_public_slug",
}

// legacyUniqueCoveredIndexDDL recreates the pre-cleanup index definitions on a
// fresh database so the upgrade migration can be exercised. The map mirrors
// the CREATE INDEX statements removed from internal/database/schema in the
// paired core change. The engine-specific entries are only recreated on the
// engine that carried them, via engineDropIndexes.
var legacyUniqueCoveredIndexDDL = map[string]string{
	"idx_api_tokens_token_hash":                       `CREATE INDEX IF NOT EXISTS idx_api_tokens_token_hash ON api_tokens(token_hash)`,
	"idx_asset_management_sets_name":                  `CREATE INDEX IF NOT EXISTS idx_asset_management_sets_name ON asset_management_sets(name)`,
	"idx_asset_permissions_key":                       `CREATE INDEX IF NOT EXISTS idx_asset_permissions_key ON asset_permissions(permission_key)`,
	"idx_asset_roles_name":                            `CREATE INDEX IF NOT EXISTS idx_asset_roles_name ON asset_roles(name)`,
	"idx_calendar_feed_tokens_token":                  `CREATE INDEX IF NOT EXISTS idx_calendar_feed_tokens_token ON calendar_feed_tokens(token)`,
	"idx_calendar_feed_tokens_user_id":                `CREATE INDEX IF NOT EXISTS idx_calendar_feed_tokens_user_id ON calendar_feed_tokens(user_id)`,
	"idx_cli_auth_codes_code":                         `CREATE INDEX IF NOT EXISTS idx_cli_auth_codes_code ON cli_auth_codes(code)`,
	"idx_collection_categories_name":                  `CREATE INDEX IF NOT EXISTS idx_collection_categories_name ON collection_categories(name)`,
	"idx_config_set_notification_settings_config_set": `CREATE INDEX IF NOT EXISTS idx_config_set_notification_settings_config_set ON configuration_set_notification_settings(configuration_set_id)`,
	"idx_contact_roles_name":                          `CREATE INDEX IF NOT EXISTS idx_contact_roles_name ON contact_roles(name)`,
	"idx_email_channel_state_channel_id":              `CREATE INDEX IF NOT EXISTS idx_email_channel_state_channel_id ON email_channel_state(channel_id)`,
	"idx_email_oauth_state_state":                     `CREATE INDEX IF NOT EXISTS idx_email_oauth_state_state ON email_oauth_state(state)`,
	"idx_email_providers_slug":                        `CREATE INDEX IF NOT EXISTS idx_email_providers_slug ON email_providers(slug)`,
	"idx_hierarchy_levels_level":                      `CREATE INDEX IF NOT EXISTS idx_hierarchy_levels_level ON hierarchy_levels(level)`,
	"idx_integration_oauth_state_state":               `CREATE INDEX IF NOT EXISTS idx_integration_oauth_state_state ON integration_oauth_state(state)`,
	"idx_integration_providers_slug":                  `CREATE INDEX IF NOT EXISTS idx_integration_providers_slug ON integration_providers(slug)`,
	"idx_issue_sync_configs_repo":                     `CREATE INDEX IF NOT EXISTS idx_issue_sync_configs_repo ON issue_sync_configs(workspace_repository_id)`,
	"idx_jira_mappings_lookup":                        `CREATE INDEX IF NOT EXISTS idx_jira_mappings_lookup ON jira_import_id_mappings(job_id, entity_type, jira_id)`,
	"idx_native_auth_codes_code":                      `CREATE INDEX IF NOT EXISTS idx_native_auth_codes_code ON native_auth_codes(code)`,
	"idx_oauth_authorization_codes_code":              `CREATE INDEX IF NOT EXISTS idx_oauth_authorization_codes_code ON oauth_authorization_codes(code)`,
	"idx_oauth_clients_client_id":                     `CREATE INDEX IF NOT EXISTS idx_oauth_clients_client_id ON oauth_clients(client_id)`,
	"idx_oauth_refresh_tokens_token_hash":             `CREATE INDEX IF NOT EXISTS idx_oauth_refresh_tokens_token_hash ON oauth_refresh_tokens(token_hash)`,
	"idx_permissions_key":                             `CREATE INDEX IF NOT EXISTS idx_permissions_key ON permissions(permission_key)`,
	"idx_plugin_registry_name":                        `CREATE INDEX IF NOT EXISTS idx_plugin_registry_name ON plugin_registry(name)`,
	"idx_portal_customers_email":                      `CREATE INDEX IF NOT EXISTS idx_portal_customers_email ON portal_customers(email)`,
	"idx_portal_magic_links_token":                    `CREATE INDEX IF NOT EXISTS idx_portal_magic_links_token ON portal_customer_magic_links(token)`,
	"idx_portal_sessions_token":                       `CREATE INDEX IF NOT EXISTS idx_portal_sessions_token ON portal_customer_sessions(session_token)`,
	"idx_recurrence_instances_item":                   `CREATE INDEX IF NOT EXISTS idx_recurrence_instances_item ON recurrence_instances(instance_item_id)`,
	"idx_recurrence_instances_rule_date":              `CREATE INDEX IF NOT EXISTS idx_recurrence_instances_rule_date ON recurrence_instances(recurrence_rule_id, scheduled_date)`,
	"idx_recurrence_rules_template":                   `CREATE INDEX IF NOT EXISTS idx_recurrence_rules_template ON recurrence_rules(template_item_id)`,
	"idx_scm_oauth_state_state":                       `CREATE INDEX IF NOT EXISTS idx_scm_oauth_state_state ON scm_oauth_state(state)`,
	"idx_scm_providers_slug":                          `CREATE INDEX IF NOT EXISTS idx_scm_providers_slug ON scm_providers(slug)`,
	"idx_sla_goal_targets_goal":                       `CREATE INDEX IF NOT EXISTS idx_sla_goal_targets_goal ON sla_goal_targets(goal_id, position)`,
	"idx_sla_goals_metric":                            `CREATE INDEX IF NOT EXISTS idx_sla_goals_metric ON sla_goals(metric_id, position)`,
	"idx_sla_metric_conditions_metric":                `CREATE INDEX IF NOT EXISTS idx_sla_metric_conditions_metric ON sla_metric_conditions(metric_id, phase, position)`,
	"idx_sso_providers_slug":                          `CREATE INDEX IF NOT EXISTS idx_sso_providers_slug ON sso_providers(slug)`,
	"idx_sso_state_tokens_state":                      `CREATE INDEX IF NOT EXISTS idx_sso_state_tokens_state ON sso_state_tokens(state)`,
	"idx_system_settings_key":                         `CREATE INDEX IF NOT EXISTS idx_system_settings_key ON system_settings(key)`,
	"idx_teams_name":                                  `CREATE INDEX IF NOT EXISTS idx_teams_name ON teams(name)`,
	"idx_todoist_task_links_item":                     `CREATE INDEX IF NOT EXISTS idx_todoist_task_links_item ON todoist_task_links(item_id)`,
	"idx_user_external_accounts_provider":             `CREATE INDEX IF NOT EXISTS idx_user_external_accounts_provider ON user_external_accounts(provider_id, external_id)`,
	"idx_user_invitations_token":                      `CREATE INDEX IF NOT EXISTS idx_user_invitations_token ON user_invitations(token)`,
	"idx_user_preferences_user_id":                    `CREATE INDEX IF NOT EXISTS idx_user_preferences_user_id ON user_preferences(user_id)`,
	"idx_user_sessions_token":                         `CREATE INDEX IF NOT EXISTS idx_user_sessions_token ON user_sessions(session_token)`,
	"idx_users_email":                                 `CREATE INDEX IF NOT EXISTS idx_users_email ON users(email)`,
	"idx_users_username":                              `CREATE INDEX IF NOT EXISTS idx_users_username ON users(username)`,
	"idx_workspace_configuration_sets_workspace_id":   `CREATE INDEX IF NOT EXISTS idx_workspace_configuration_sets_workspace_id ON workspace_configuration_sets(workspace_id)`,
	"idx_workspace_roles_name":                        `CREATE INDEX IF NOT EXISTS idx_workspace_roles_name ON workspace_roles(name)`,
}

// engineDropIndexes returns the index names the migration drops on the active
// engine by parsing its own body, so the test cannot drift from the catalog.
func engineDropIndexes(t *testing.T) []string {
	t.Helper()
	migration := findMigration(t, uniqueCoveredIndexesMigration)
	if testutils.IsPostgres() {
		array := regexp.MustCompile(`(?s)ARRAY\[(.*?)\] LOOP`).FindStringSubmatch(migration.Postgres)
		if array == nil {
			t.Fatal("PostgreSQL migration body has no index array")
		}
		matches := regexp.MustCompile(`'([a-z0-9_]+)'`).FindAllStringSubmatch(array[1], -1)
		names := make([]string, 0, len(matches))
		for _, m := range matches {
			names = append(names, m[1])
		}
		return names
	}
	matches := regexp.MustCompile(`DROP INDEX IF EXISTS (\S+);`).FindAllStringSubmatch(migration.SQLite, -1)
	if len(matches) == 0 {
		t.Fatal("SQLite migration body has no DROP INDEX statements")
	}
	names := make([]string, 0, len(matches))
	for _, m := range matches {
		names = append(names, m[1])
	}
	return names
}

// TestUniqueCoveredLookupIndexesDroppedOnFreshInstall proves the fresh schema
// no longer creates a second B-tree for keys that a unique constraint already
// indexes.
func TestUniqueCoveredLookupIndexesDroppedOnFreshInstall(t *testing.T) {
	tdb := testutils.CreateTestDB(t, true)
	defer tdb.Close()
	db := tdb.GetDatabase()

	for _, name := range engineDropIndexes(t) {
		if indexExists(t, db, name) {
			t.Errorf("redundant index %s is still present after schema init", name)
		}
	}
}

// TestUniqueCoveredLookupIndexesMigrationUpgradesExistingDatabase recreates
// every index a pre-cleanup database still carries, clears the migration row,
// and re-runs initialization. The migration must drop them all while the
// unique constraint keeps enforcing the key.
func TestUniqueCoveredLookupIndexesMigrationUpgradesExistingDatabase(t *testing.T) {
	tdb := testutils.CreateTestDB(t, true)
	defer tdb.Close()

	names := engineDropIndexes(t)
	for _, name := range names {
		ddl, ok := legacyUniqueCoveredIndexDDL[name]
		if !ok {
			t.Fatalf("no legacy DDL recorded for %s", name)
		}
		if _, err := tdb.Exec(ddl); err != nil {
			t.Fatalf("recreate %s: %v", name, err)
		}
	}
	if _, err := tdb.Exec(`DELETE FROM schema_migrations WHERE version = ?`, uniqueCoveredIndexesMigration); err != nil {
		t.Fatalf("clear migration row: %v", err)
	}

	if err := tdb.Initialize(); err != nil {
		t.Fatalf("re-run initialization: %v", err)
	}
	if err := tdb.Initialize(); err != nil {
		t.Fatalf("repeat initialization: %v", err)
	}

	db := tdb.GetDatabase()
	for _, name := range names {
		if indexExists(t, db, name) {
			t.Errorf("redundant index %s survived the upgrade migration", name)
		}
	}

	// sso_providers.slug is one of the dropped explicit indexes; the table's
	// UNIQUE constraint must still reject a duplicate.
	if _, err := tdb.Exec(`INSERT INTO sso_providers (slug, name) VALUES ('upgrade-slug', 'One')`); err != nil {
		t.Fatalf("seed sso_providers: %v", err)
	}
	if _, err := tdb.Exec(`INSERT INTO sso_providers (slug, name) VALUES ('upgrade-slug', 'Two')`); err == nil {
		t.Fatal("duplicate sso_providers.slug was accepted after the upgrade migration")
	}
}

// TestUniqueCoveredIndexesMigrationKeepsLegacyUniqueIndexes guards the two
// indexes that are the only single-column uniqueness guarantee on databases
// upgraded from the pre-0.8.5 layouts. The fresh-schema cleanup removes them,
// but the upgrade migration must not.
func TestUniqueCoveredIndexesMigrationKeepsLegacyUniqueIndexes(t *testing.T) {
	migration := findMigration(t, uniqueCoveredIndexesMigration)
	for _, name := range legacyOnlyUniqueIndexes {
		if strings.Contains(migration.SQLite, name) {
			t.Errorf("SQLite upgrade migration drops legacy-only unique index %s", name)
		}
		if strings.Contains(migration.Postgres, name) {
			t.Errorf("PostgreSQL upgrade migration drops legacy-only unique index %s", name)
		}
	}
}

// TestUniqueCoveredIndexesMigrationKeepsConfigSetReassignment models the
// pre-0.8.5 configuration_set_notification_settings layout: a two-column
// UNIQUE constraint with the named single-column index as the only
// one-per-set guarantee. The migration must leave that index in place so the
// ON CONFLICT(configuration_set_id) upsert keeps working.
func TestUniqueCoveredIndexesMigrationKeepsConfigSetReassignment(t *testing.T) {
	if testutils.IsPostgres() {
		tdb := testutils.CreateTestDB(t, true)
		defer tdb.Close()
		// A fresh PostgreSQL database already carries the legacy two-column
		// constraint plus the named single-column index.
		rerunUniqueCoveredIndexesMigration(t, tdb)
		db := tdb.GetDatabase()
		if !indexExists(t, db, "uq_config_set_notification_setting_one_per_set") {
			t.Fatal("migration dropped the only single-column uniqueness guarantee")
		}
		assertConfigSetReassignment(t, tdb)
		return
	}

	db, err := database.NewSQLiteDBWithPoolSizes(filepath.Join(t.TempDir(), "legacy-config.db"), 1, 1)
	if err != nil {
		t.Fatalf("open scratch sqlite: %v", err)
	}
	defer func() { _ = db.Close() }()
	if _, err := db.ExecWrite(`CREATE TABLE configuration_set_notification_settings (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		configuration_set_id INTEGER NOT NULL,
		notification_setting_id INTEGER NOT NULL,
		UNIQUE(configuration_set_id, notification_setting_id)
	)`); err != nil {
		t.Fatalf("seed legacy link table: %v", err)
	}
	if _, err := db.ExecWrite(`CREATE UNIQUE INDEX uq_config_set_notification_setting_one_per_set ON configuration_set_notification_settings(configuration_set_id)`); err != nil {
		t.Fatalf("seed legacy named index: %v", err)
	}
	migration := findMigration(t, uniqueCoveredIndexesMigration)
	if _, err := db.ExecWrite(migration.SQLite); err != nil {
		t.Fatalf("run migration body: %v", err)
	}
	if !indexExists(t, db, "uq_config_set_notification_setting_one_per_set") {
		t.Fatal("migration dropped the only single-column uniqueness guarantee")
	}
	upsert := `INSERT INTO configuration_set_notification_settings (configuration_set_id, notification_setting_id)
		VALUES (?, ?)
		ON CONFLICT(configuration_set_id) DO UPDATE SET notification_setting_id = excluded.notification_setting_id`
	if _, err := db.ExecWrite(upsert, 1, 1); err != nil {
		t.Fatalf("assign notification: %v", err)
	}
	if _, err := db.ExecWrite(upsert, 1, 2); err != nil {
		t.Fatalf("reassign notification: %v", err)
	}
	var setting int
	if err := db.QueryRow(`SELECT notification_setting_id FROM configuration_set_notification_settings WHERE configuration_set_id = 1`).Scan(&setting); err != nil {
		t.Fatalf("read reassigned notification: %v", err)
	}
	if setting != 2 {
		t.Fatalf("reassigned notification_setting_id = %d, want 2", setting)
	}
}

// TestUniqueCoveredIndexesMigrationKeepsCollectionSlugUniqueness models the
// layout the historical collections upgrade produced: public_slug added as
// plain TEXT with uniqueness enforced only by idx_collections_public_slug. The
// migration must keep the index and duplicates must still be rejected.
func TestUniqueCoveredIndexesMigrationKeepsCollectionSlugUniqueness(t *testing.T) {
	if testutils.IsPostgres() {
		tdb := testutils.CreateTestDB(t, true)
		defer tdb.Close()
		if _, err := tdb.Exec(`ALTER TABLE collections DROP CONSTRAINT IF EXISTS collections_public_slug_key`); err != nil {
			t.Fatalf("drop collections slug constraint: %v", err)
		}
		if _, err := tdb.Exec(`CREATE UNIQUE INDEX IF NOT EXISTS idx_collections_public_slug ON collections(public_slug)`); err != nil {
			t.Fatalf("seed legacy slug index: %v", err)
		}
		rerunUniqueCoveredIndexesMigration(t, tdb)
		db := tdb.GetDatabase()
		if !indexExists(t, db, "idx_collections_public_slug") {
			t.Fatal("migration dropped the only public_slug uniqueness guarantee")
		}
		assertDuplicateSlugRejected(t, tdb)
		return
	}

	db, err := database.NewSQLiteDBWithPoolSizes(filepath.Join(t.TempDir(), "legacy-collections.db"), 1, 1)
	if err != nil {
		t.Fatalf("open scratch sqlite: %v", err)
	}
	defer func() { _ = db.Close() }()
	if _, err := db.ExecWrite(`CREATE TABLE collections (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		name TEXT NOT NULL,
		public_slug TEXT
	)`); err != nil {
		t.Fatalf("seed legacy collections table: %v", err)
	}
	if _, err := db.ExecWrite(`CREATE UNIQUE INDEX idx_collections_public_slug ON collections(public_slug)`); err != nil {
		t.Fatalf("seed legacy slug index: %v", err)
	}
	migration := findMigration(t, uniqueCoveredIndexesMigration)
	if _, err := db.ExecWrite(migration.SQLite); err != nil {
		t.Fatalf("run migration body: %v", err)
	}
	if !indexExists(t, db, "idx_collections_public_slug") {
		t.Fatal("migration dropped the only public_slug uniqueness guarantee")
	}
	if _, err := db.ExecWrite(`INSERT INTO collections (name, public_slug) VALUES ('One', 'dup-slug')`); err != nil {
		t.Fatalf("seed collection: %v", err)
	}
	if _, err := db.ExecWrite(`INSERT INTO collections (name, public_slug) VALUES ('Two', 'dup-slug')`); err == nil {
		t.Fatal("duplicate public_slug was accepted after the migration")
	}
}

// TestUniqueCoveredIndexesMigrationScopesPostgresDrops proves the migration
// only drops indexes in the schema its check inspected. With a second schema
// first on the search_path, an unqualified DROP would fall through and remove
// a same-named index from the default schema.
func TestUniqueCoveredIndexesMigrationScopesPostgresDrops(t *testing.T) {
	if !testutils.IsPostgres() {
		t.Skip("PostgreSQL schema qualification only")
	}
	tdb := testutils.CreateTestDB(t, true)
	defer tdb.Close()
	db := tdb.GetDatabase()

	if _, err := tdb.Exec(`CREATE SCHEMA IF NOT EXISTS migration_probe`); err != nil {
		t.Fatalf("create probe schema: %v", err)
	}
	if _, err := tdb.Exec(`CREATE TABLE migration_probe.probe (slug text)`); err != nil {
		t.Fatalf("create probe table: %v", err)
	}
	// A dropped index in the probe schema triggers the migration check.
	if _, err := tdb.Exec(`CREATE INDEX idx_users_email ON migration_probe.probe(slug)`); err != nil {
		t.Fatalf("create probe index: %v", err)
	}
	// The victim: same name in the default schema, but not in the probe schema.
	if _, err := tdb.Exec(`CREATE INDEX idx_teams_name ON teams(name)`); err != nil {
		t.Fatalf("create victim index: %v", err)
	}

	migration := findMigration(t, uniqueCoveredIndexesMigration)
	tx, err := db.Begin()
	if err != nil {
		t.Fatalf("begin transaction: %v", err)
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.Exec(`SET LOCAL search_path = migration_probe, public`); err != nil {
		t.Fatalf("set search_path: %v", err)
	}
	if _, err := tx.Exec(migration.Postgres); err != nil {
		t.Fatalf("run migration body: %v", err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatalf("commit: %v", err)
	}

	var victim int
	if err := db.QueryRow(`SELECT COUNT(*) FROM pg_indexes WHERE schemaname = 'public' AND indexname = 'idx_teams_name'`).Scan(&victim); err != nil {
		t.Fatalf("count victim index: %v", err)
	}
	if victim != 1 {
		t.Fatal("migration dropped a same-named index from another schema")
	}
}

// TestUniqueCoveredLookupIndexesMigrationFreshInstallStampsWithoutRunning
// asserts the check reports the effect present on a fresh install, so the
// runner stamps the migration instead of dropping indexes that never existed.
func TestUniqueCoveredLookupIndexesMigrationFreshInstallStampsWithoutRunning(t *testing.T) {
	fresh := testutils.CreateTestDB(t, true)
	defer fresh.Close()

	migration := findMigration(t, uniqueCoveredIndexesMigration)
	check := migration.CheckSQLite
	if testutils.IsPostgres() {
		check = migration.CheckPostgres
	}
	var applied int
	if err := fresh.QueryRow(check).Scan(&applied); err != nil {
		t.Fatalf("run fresh-install check: %v", err)
	}
	if applied != 1 {
		t.Fatalf("fresh-install check reported %d, want 1 (effect already present)", applied)
	}
	var stamps int
	if err := fresh.QueryRow(`SELECT COUNT(*) FROM schema_migrations WHERE version = ?`, uniqueCoveredIndexesMigration).Scan(&stamps); err != nil {
		t.Fatalf("count migration stamps: %v", err)
	}
	if stamps != 1 {
		t.Fatalf("migration stamps = %d, want 1", stamps)
	}
}

// TestUniqueCoveredLookupUsesConstraintIndex proves a dropped lookup still
// resolves to the constraint-backed index, so removing the explicit copy does
// not push the query back to a scan.
func TestUniqueCoveredLookupUsesConstraintIndex(t *testing.T) {
	tdb := testutils.CreateTestDB(t, true)
	defer tdb.Close()
	db := tdb.GetDatabase()

	for i := 0; i < 500; i++ {
		if _, err := tdb.Exec(`INSERT INTO sso_providers (slug, name) VALUES (?, ?)`,
			fmt.Sprintf("provider-%04d", i), "Provider"); err != nil {
			t.Fatalf("seed sso_providers row %d: %v", i, err)
		}
	}
	if _, err := tdb.Exec(`ANALYZE sso_providers`); err != nil {
		t.Fatalf("analyze sso_providers: %v", err)
	}

	plan := explainQueryPlan(t, db, `SELECT id FROM sso_providers WHERE slug = ?`, "provider-0001")
	if testutils.IsPostgres() {
		if strings.Contains(plan, "Seq Scan") {
			t.Fatalf("sso_providers slug lookup falls back to a sequential scan:\n%s", plan)
		}
		if !strings.Contains(plan, "sso_providers_slug_key") {
			t.Fatalf("slug lookup does not use the constraint index:\n%s", plan)
		}
		return
	}
	if strings.Contains(plan, "SCAN sso_providers") {
		t.Fatalf("slug lookup performs a full table scan:\n%s", plan)
	}
	if !strings.Contains(plan, "sqlite_autoindex_sso_providers_1") {
		t.Fatalf("slug lookup does not use the constraint autoindex:\n%s", plan)
	}
}

func rerunUniqueCoveredIndexesMigration(t *testing.T, tdb *testutils.TestDB) {
	t.Helper()
	if _, err := tdb.Exec(`DELETE FROM schema_migrations WHERE version = ?`, uniqueCoveredIndexesMigration); err != nil {
		t.Fatalf("clear migration row: %v", err)
	}
	if err := tdb.Initialize(); err != nil {
		t.Fatalf("re-run initialization: %v", err)
	}
}

func assertConfigSetReassignment(t *testing.T, tdb *testutils.TestDB) {
	t.Helper()
	var configSetID, settingID int64
	if err := tdb.QueryRowWrite(`INSERT INTO configuration_sets (name) VALUES ('cfg') RETURNING id`).Scan(&configSetID); err != nil {
		t.Fatalf("seed configuration set: %v", err)
	}
	if err := tdb.QueryRowWrite(`INSERT INTO notification_settings (name) VALUES ('ns') RETURNING id`).Scan(&settingID); err != nil {
		t.Fatalf("seed notification setting: %v", err)
	}
	upsert := `INSERT INTO configuration_set_notification_settings (configuration_set_id, notification_setting_id)
		VALUES (?, ?)
		ON CONFLICT(configuration_set_id) DO UPDATE SET notification_setting_id = excluded.notification_setting_id`
	if _, err := tdb.Exec(upsert, configSetID, settingID); err != nil {
		t.Fatalf("assign notification: %v", err)
	}
	if _, err := tdb.Exec(upsert, configSetID, settingID); err != nil {
		t.Fatalf("reassign notification: %v", err)
	}
}

func assertDuplicateSlugRejected(t *testing.T, tdb *testutils.TestDB) {
	t.Helper()
	if _, err := tdb.Exec(`INSERT INTO collections (name, public_slug) VALUES ('One', 'dup-slug')`); err != nil {
		t.Fatalf("seed collection: %v", err)
	}
	if _, err := tdb.Exec(`INSERT INTO collections (name, public_slug) VALUES ('Two', 'dup-slug')`); err == nil {
		t.Fatal("duplicate public_slug was accepted after the migration")
	}
}
