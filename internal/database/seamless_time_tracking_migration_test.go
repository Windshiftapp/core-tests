//go:build test

package database_test

import (
	"testing"

	"windshift/internal/testutils"
)

// TestSeamlessTimeTrackingMigrationUpgradesExistingSchema models the schema a
// production database reaches before the draft-worklog migration: a NOT NULL
// active_timers.project_id and no draft tables. It then verifies the migration
// preserves a running timer, makes project_id nullable, restores the
// timer-per-user uniqueness, and creates the draft tables.
func TestSeamlessTimeTrackingMigrationUpgradesExistingSchema(t *testing.T) {
	tdb := testutils.CreateTestDB(t, true)
	t.Cleanup(func() { _ = tdb.Close() })
	db := tdb.GetDatabase()

	var userID, workspaceID, customerID, projectID int
	if err := db.QueryRowWrite(`INSERT INTO users (email, username, first_name, last_name) VALUES ('migrate-timer@example.test', 'migrate-timer', 'Migrate', 'Timer') RETURNING id`).Scan(&userID); err != nil {
		t.Fatalf("insert user: %v", err)
	}
	if err := db.QueryRowWrite(`INSERT INTO workspaces (name, key, description, active) VALUES ('Migration workspace', 'MGW', '', true) RETURNING id`).Scan(&workspaceID); err != nil {
		t.Fatalf("insert workspace: %v", err)
	}
	if err := db.QueryRowWrite(`INSERT INTO customer_organisations (name) VALUES ('Migration customer') RETURNING id`).Scan(&customerID); err != nil {
		t.Fatalf("insert customer: %v", err)
	}
	if err := db.QueryRowWrite(`INSERT INTO time_projects (customer_id, name, status) VALUES (?, 'Migration project', 'Active') RETURNING id`, customerID).Scan(&projectID); err != nil {
		t.Fatalf("insert project: %v", err)
	}
	if _, err := db.ExecWrite(`INSERT INTO active_timers (workspace_id, project_id, user_id, description, start_time_utc, created_at) VALUES (?, ?, ?, 'running', 100, 100)`, workspaceID, projectID, userID); err != nil {
		t.Fatalf("insert running timer: %v", err)
	}

	// Restore each engine's pre-migration constraint before reapplying.
	queries := []string{
		`DROP TABLE IF EXISTS time_worklog_bookings`,
		`DROP TABLE IF EXISTS time_worklog_drafts`,
	}
	if tdb.Engine == "postgres" {
		queries = append(queries, `ALTER TABLE active_timers ALTER COLUMN project_id SET NOT NULL`)
	} else {
		queries = append(queries,
			`CREATE TABLE active_timers_old (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			workspace_id INTEGER NOT NULL,
			item_id INTEGER,
			project_id INTEGER NOT NULL,
			user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
			description TEXT NOT NULL,
			start_time_utc INTEGER NOT NULL,
			created_at INTEGER NOT NULL,
			FOREIGN KEY (workspace_id) REFERENCES workspaces(id) ON DELETE CASCADE,
			FOREIGN KEY (item_id) REFERENCES items(id) ON DELETE SET NULL,
			FOREIGN KEY (project_id) REFERENCES time_projects(id) ON DELETE CASCADE
		)`,
			`INSERT INTO active_timers_old (id, workspace_id, item_id, project_id, user_id, description, start_time_utc, created_at)
			SELECT id, workspace_id, item_id, project_id, user_id, description, start_time_utc, created_at FROM active_timers`,
			`DROP TABLE active_timers`,
			`ALTER TABLE active_timers_old RENAME TO active_timers`,
			`CREATE UNIQUE INDEX idx_active_timers_user_id ON active_timers(user_id)`,
		)
	}
	queries = append(queries, `DELETE FROM schema_migrations WHERE version IN ('20261123_active_timer_nullable_project', '20261124_time_worklog_drafts')`)
	for _, query := range queries {
		if _, err := db.ExecWrite(query); err != nil {
			t.Fatalf("model old schema (%s): %v", query, err)
		}
	}

	if err := db.Initialize(); err != nil {
		t.Fatalf("re-run migrations: %v", err)
	}

	// The running timer survived with its project intact.
	var timerCount int
	if err := db.QueryRow(`SELECT COUNT(*) FROM active_timers WHERE user_id = ? AND project_id = ?`, userID, projectID).Scan(&timerCount); err != nil {
		t.Fatalf("count surviving timer: %v", err)
	}
	if timerCount != 1 {
		t.Fatalf("surviving timers = %d, want 1", timerCount)
	}

	// project_id is now nullable.
	var notNull int
	nullabilityQuery := `SELECT "notnull" FROM pragma_table_info('active_timers') WHERE name = 'project_id'`
	if tdb.Engine == "postgres" {
		nullabilityQuery = `SELECT CASE WHEN is_nullable = 'YES' THEN 0 ELSE 1 END FROM information_schema.columns WHERE table_schema = current_schema() AND table_name = 'active_timers' AND column_name = 'project_id'`
	}
	if err := db.QueryRow(nullabilityQuery).Scan(&notNull); err != nil {
		t.Fatalf("read project_id nullability: %v", err)
	}
	if notNull != 0 {
		t.Fatalf("active_timers.project_id notnull = %d, want 0", notNull)
	}

	// The unique timer-per-user index was recreated.
	var indexCount int
	indexQuery := `SELECT COUNT(*) FROM sqlite_master WHERE type = 'index' AND name = 'idx_active_timers_user_id'`
	if tdb.Engine == "postgres" {
		indexQuery = `SELECT COUNT(*) FROM pg_indexes WHERE schemaname = current_schema() AND indexname = 'idx_active_timers_user_id'`
	}
	if err := db.QueryRow(indexQuery).Scan(&indexCount); err != nil {
		t.Fatalf("count unique index: %v", err)
	}
	if indexCount != 1 {
		t.Fatalf("unique user index count = %d, want 1", indexCount)
	}

	// Draft tables were created.
	var tableCount int
	tablesQuery := `SELECT COUNT(*) FROM sqlite_master WHERE type = 'table' AND name IN ('time_worklog_drafts', 'time_worklog_bookings')`
	if tdb.Engine == "postgres" {
		tablesQuery = `SELECT COUNT(*) FROM information_schema.tables WHERE table_schema = current_schema() AND table_name IN ('time_worklog_drafts', 'time_worklog_bookings')`
	}
	if err := db.QueryRow(tablesQuery).Scan(&tableCount); err != nil {
		t.Fatalf("count draft tables: %v", err)
	}
	if tableCount != 2 {
		t.Fatalf("draft table count = %d, want 2", tableCount)
	}

	// A projectless timer can now be inserted for a different user.
	var secondUserID int
	if err := db.QueryRowWrite(`INSERT INTO users (email, username, first_name, last_name) VALUES ('migrate-timer2@example.test', 'migrate-timer2', 'Second', 'Timer') RETURNING id`).Scan(&secondUserID); err != nil {
		t.Fatalf("insert second user: %v", err)
	}
	if _, err := db.ExecWrite(`INSERT INTO active_timers (workspace_id, project_id, user_id, description, start_time_utc, created_at) VALUES (?, NULL, ?, 'projectless', 200, 200)`, workspaceID, secondUserID); err != nil {
		t.Fatalf("insert projectless timer: %v", err)
	}

	// The unique index still enforces one timer per user.
	if _, err := db.ExecWrite(`INSERT INTO active_timers (workspace_id, project_id, user_id, description, start_time_utc, created_at) VALUES (?, NULL, ?, 'duplicate', 300, 300)`, workspaceID, secondUserID); err == nil {
		t.Fatal("duplicate timer for the same user was accepted")
	}
}
