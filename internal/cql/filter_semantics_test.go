//go:build test

package cql_test

import (
	"sort"
	"strings"
	"testing"
	"time"

	"windshift/internal/cql"
	"windshift/internal/database"
	"windshift/internal/services"
	"windshift/internal/testutils"
)

// These tests execute generated SQL against the production schema so they
// assert which records match, not merely that a query compiles. They cover the
// item-key, calendar-date, and named-user semantics that the frontend filter
// catalog advertises.

func openFilterSemanticsDB(t *testing.T) database.Database {
	t.Helper()
	tdb := testutils.CreateSQLiteTestDB(t, true)
	t.Cleanup(func() { _ = tdb.Close() })
	return tdb.GetDatabase()
}

func execFixture(t *testing.T, db database.Database, query string, args ...any) {
	t.Helper()
	if _, err := db.Exec(query, args...); err != nil {
		t.Fatalf("fixture %q: %v", query, err)
	}
}

func createFilterItem(t *testing.T, db database.Database, params services.ItemCreationParams) int64 {
	t.Helper()
	id, err := services.CreateItem(db, params)
	if err != nil {
		t.Fatalf("create %q: %v", params.Title, err)
	}
	return id
}

func parseFilter(t *testing.T, query string) *cql.ASTNode {
	t.Helper()
	tokens, err := cql.NewTokenizer(query).Tokenize()
	if err != nil {
		t.Fatalf("tokenize %q: %v", query, err)
	}
	ast, err := cql.NewParser(tokens).Parse()
	if err != nil {
		t.Fatalf("parse %q: %v", query, err)
	}
	return ast
}

// matchingItemIDs runs a QL predicate over the item list joins and returns the
// ids that survive, sorted ascending.
func matchingItemIDs(t *testing.T, db database.Database, ql string) []int {
	t.Helper()
	where, args, err := cql.NewSQLGenerator(nil, nil, db.GetDriverName()).GenerateSQL(parseFilter(t, ql))
	if err != nil {
		t.Fatalf("generate %q: %v", ql, err)
	}
	return matchingReferenceIDs(t, db, "SELECT i.id FROM items i JOIN workspaces w ON i.workspace_id = w.id WHERE "+where+" ORDER BY i.id", args)
}

func matchingReferenceIDs(t *testing.T, db database.Database, sqlText string, args []any) []int {
	t.Helper()
	rows, err := db.Query(sqlText, args...)
	if err != nil {
		t.Fatalf("query %q: %v", sqlText, err)
	}
	defer rows.Close()

	var ids []int
	for rows.Next() {
		var id int
		if err := rows.Scan(&id); err != nil {
			t.Fatalf("scan: %v", err)
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("rows: %v", err)
	}
	sort.Ints(ids)
	return ids
}

func assertMatchingIDs(t *testing.T, got, want []int) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("matching ids = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("matching ids = %v, want %v", got, want)
		}
	}
}

// TestItemKeyRangeComparesNumericallyWithinWorkspace pins the key-range
// behavior: the item number is compared as an integer inside the named
// workspace, so PROJ-2 is below PROJ-1500 and another workspace never leaks in.
func TestItemKeyRangeComparesNumericallyWithinWorkspace(t *testing.T) {
	db := openFilterSemanticsDB(t)
	execFixture(t, db, `INSERT INTO workspaces (id, key, name) VALUES (1, 'PROJ', 'Project'), (2, 'BHP', 'BHP')`)
	for _, number := range []int{1, 2, 1500, 1600} {
		createFilterItem(t, db, services.ItemCreationParams{WorkspaceID: 1, Title: "Project item", PinnedItemNumber: &number})
	}
	otherNumber := 9999
	createFilterItem(t, db, services.ItemCreationParams{WorkspaceID: 2, Title: "BHP item", PinnedItemNumber: &otherNumber})

	assertMatchingIDs(t, matchingItemIDs(t, db, `key >= "PROJ-1500"`), []int{3, 4})
	assertMatchingIDs(t, matchingItemIDs(t, db, `key < "PROJ-2"`), []int{1})
	assertMatchingIDs(t, matchingItemIDs(t, db, `key = "PROJ-2"`), []int{2})
	assertMatchingIDs(t, matchingItemIDs(t, db, `key IN ("PROJ-1", "PROJ-1500")`), []int{1, 3})
}

func TestItemKeyRangeRejectsNonKeyValues(t *testing.T) {
	cases := []string{`key > "1500"`, `key > 1500`, `key > "PROJ-zero"`, `key > "PROJ-0"`}
	for _, ql := range cases {
		t.Run(ql, func(t *testing.T) {
			if _, _, err := cql.NewSQLGenerator(nil, nil, "sqlite").GenerateSQL(parseFilter(t, ql)); err == nil {
				t.Fatalf("generate %q succeeded, want a KEY-NUMBER validation error", ql)
			}
		})
	}
}

// TestCalendarDateComparisonMatchesTheWholeDay pins calendar-day semantics for
// timestamp-backed columns while leaving full timestamps untouched.
func TestCalendarDateComparisonMatchesTheWholeDay(t *testing.T) {
	db := openFilterSemanticsDB(t)
	execFixture(t, db, `INSERT INTO workspaces (id, key, name) VALUES (1, 'PROJ', 'Project')`)
	for _, row := range []struct {
		created string
		due     any
	}{
		{"2026-11-27 00:00:00 +0000 UTC", "2026-11-27"},
		{"2026-11-27 14:32:10", "2026-11-28"},
		{"2026-11-28 09:00:00", "2026-11-29"},
		{"2026-11-26 23:59:59", nil},
	} {
		id := createFilterItem(t, db, services.ItemCreationParams{WorkspaceID: 1, Title: "Calendar item"})
		// Preserve both legacy SQLite timestamp encodings for exact comparisons.
		execFixture(t, db, `UPDATE items SET created_at = ?, due_date = ? WHERE id = ?`, row.created, row.due, id)
	}

	assertMatchingIDs(t, matchingItemIDs(t, db, `createdAt = "2026-11-27"`), []int{1, 2})
	assertMatchingIDs(t, matchingItemIDs(t, db, `createdAt > "2026-11-27"`), []int{3})
	assertMatchingIDs(t, matchingItemIDs(t, db, `createdAt < "2026-11-27"`), []int{4})
	assertMatchingIDs(t, matchingItemIDs(t, db, `createdAt IN ("2026-11-27", "2026-11-29")`), []int{1, 2})
	// A mixed list expands the plain date and keeps the full timestamp exact.
	assertMatchingIDs(t, matchingItemIDs(t, db, `createdAt IN ("2026-11-27", "2026-11-28 09:00:00")`), []int{1, 2, 3})
	assertMatchingIDs(t, matchingItemIDs(t, db, `dueDate = "2026-11-27"`), []int{1})

	// A full timestamp keeps exact-instant semantics and does not widen to a day.
	assertMatchingIDs(t, matchingItemIDs(t, db, `createdAt = "2026-11-27 14:32:10"`), []int{2})
}

func TestCalendarDateBoundsBindByDriver(t *testing.T) {
	ast := parseFilter(t, `createdAt = "2026-11-27"`)

	_, sqliteArgs, err := cql.NewSQLGenerator(nil, nil, "sqlite").GenerateSQL(ast)
	if err != nil {
		t.Fatalf("sqlite generate: %v", err)
	}
	if len(sqliteArgs) != 2 || sqliteArgs[0] != "2026-11-27" || sqliteArgs[1] != "2026-11-28" {
		t.Fatalf("sqlite args = %#v, want YYYY-MM-DD bounds", sqliteArgs)
	}

	_, pgArgs, err := cql.NewSQLGenerator(nil, nil, "postgres").GenerateSQL(ast)
	if err != nil {
		t.Fatalf("postgres generate: %v", err)
	}
	if len(pgArgs) != 2 {
		t.Fatalf("postgres args = %#v, want two time bounds", pgArgs)
	}
	for i, want := range []time.Time{
		time.Date(2026, 11, 27, 0, 0, 0, 0, time.UTC),
		time.Date(2026, 11, 28, 0, 0, 0, 0, time.UTC),
	} {
		got, ok := pgArgs[i].(time.Time)
		if !ok || !got.Equal(want) {
			t.Fatalf("postgres args[%d] = %#v, want %v", i, pgArgs[i], want)
		}
	}
}

// TestUserFieldComparisonsResolveNames pins the user-resolution behavior:
// display name, username, email, and group name all match, while numeric IDs
// stay on the direct integer path.
func TestUserFieldComparisonsResolveNames(t *testing.T) {
	db := openFilterSemanticsDB(t)
	execFixture(t, db, `INSERT INTO workspaces (id, key, name) VALUES (1, 'PROJ', 'Project')`)
	execFixture(t, db, `INSERT INTO users (id, username, email, first_name, last_name) VALUES
		(7, 'jane', 'jane@example.com', 'Jane', 'Doe'),
		(8, 'john', 'john@example.com', 'John', 'Smith')`)
	execFixture(t, db, `INSERT INTO groups (id, name) VALUES (1, 'Support Team')`)
	execFixture(t, db, `INSERT INTO group_members (group_id, user_id) VALUES (1, 8)`)
	for _, userID := range []int{7, 8} {
		createFilterItem(t, db, services.ItemCreationParams{
			WorkspaceID: 1, Title: "Assigned", AssigneeID: &userID, CreatorID: &userID, ReporterID: &userID,
		})
	}
	createFilterItem(t, db, services.ItemCreationParams{WorkspaceID: 1, Title: "Unassigned"})

	assertMatchingIDs(t, matchingItemIDs(t, db, `assignee = "Jane Doe"`), []int{1})
	assertMatchingIDs(t, matchingItemIDs(t, db, `assignee = "jane"`), []int{1})
	assertMatchingIDs(t, matchingItemIDs(t, db, `assignee = "jane@example.com"`), []int{1})
	assertMatchingIDs(t, matchingItemIDs(t, db, `assignee = 7`), []int{1})
	assertMatchingIDs(t, matchingItemIDs(t, db, `assignee = "Support Team"`), []int{2})
	assertMatchingIDs(t, matchingItemIDs(t, db, `assignee IN ("Support Team", "Jane Doe")`), []int{1, 2})
	// A mixed list matches numeric IDs and names independently.
	assertMatchingIDs(t, matchingItemIDs(t, db, `assignee IN (7, "John Smith")`), []int{1, 2})
	// A bare identifier that names another field stays a column reference.
	assertMatchingIDs(t, matchingItemIDs(t, db, `assignee = reporter`), []int{1, 2})
	assertMatchingIDs(t, matchingItemIDs(t, db, `assignee = "reporter"`), nil)
	assertMatchingIDs(t, matchingItemIDs(t, db, `assignee ~ "Jane"`), []int{1})
	assertMatchingIDs(t, matchingItemIDs(t, db, `creator = "Jane Doe"`), []int{1})
	assertMatchingIDs(t, matchingItemIDs(t, db, `reporter = "Support Team"`), []int{2})
}

func TestUserFieldOrderingIsRejectedForNames(t *testing.T) {
	ast := parseFilter(t, `assignee > "Jane"`)
	if _, _, err := cql.NewSQLGenerator(nil, nil, "sqlite").GenerateSQL(ast); err == nil {
		t.Fatal("expected ordering comparison on a named user to be rejected")
	}
}

// TestUserFieldSubqueriesAvoidDuplicatingFieldArgs guards the placeholder count
// for JSON-backed user fields, whose left expression carries a bound argument.
func TestUserFieldComparisonHasBalancedPlaceholders(t *testing.T) {
	ast := parseFilter(t, `assignee = "Jane Doe"`)
	where, args, err := cql.NewSQLGenerator(nil, nil, "sqlite").GenerateSQL(ast)
	if err != nil {
		t.Fatalf("generate: %v", err)
	}
	if count := strings.Count(where, "?"); count != len(args) {
		t.Fatalf("placeholder count %d != arg count %d in %q", count, len(args), where)
	}
}

// TestMixedListPlaceholdersAreBalanced guards the per-operand expansion for
// mixed user and date IN lists, where each operand contributes its own clause.
func TestMixedListPlaceholdersAreBalanced(t *testing.T) {
	cases := []string{
		`assignee IN (7, "John Smith")`,
		`assignee NOT IN (7, "John Smith", "Support Team")`,
		`createdAt IN ("2026-11-27", "2026-11-28 09:00:00")`,
		`createdAt NOT IN ("2026-11-27", "2026-11-28 09:00:00")`,
	}
	for _, ql := range cases {
		t.Run(ql, func(t *testing.T) {
			where, args, err := cql.NewSQLGenerator(nil, nil, "sqlite").GenerateSQL(parseFilter(t, ql))
			if err != nil {
				t.Fatalf("generate %q: %v", ql, err)
			}
			if count := strings.Count(where, "?"); count != len(args) {
				t.Fatalf("placeholder count %d != arg count %d in %q", count, len(args), where)
			}
		})
	}
}
