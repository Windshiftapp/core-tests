//go:build test

package testutils

import (
	"database/sql"
	"fmt"
	"testing"

	"windshift/internal/database"
)

// TestManagementReads records reads for replay after the operation has closed its rows.
type TestManagementReads struct {
	database.Database
	Reads []TestManagementRead
}

type TestManagementRead struct {
	SQL  string
	Args []any
}

func (d *TestManagementReads) Query(query string, args ...any) (*sql.Rows, error) {
	d.Reads = append(d.Reads, TestManagementRead{query, append([]any(nil), args...)})
	return d.Database.Query(query, args...)
}

func (d *TestManagementReads) QueryRow(query string, args ...any) *sql.Row {
	d.Reads = append(d.Reads, TestManagementRead{query, append([]any(nil), args...)})
	return d.Database.QueryRow(query, args...)
}

func (d *TestManagementReads) Measure(t *testing.T, read TestManagementRead) (count, bytes int) {
	t.Helper()
	rows, err := d.Database.Query(read.SQL, read.Args...)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	cols, err := rows.Columns()
	if err != nil {
		t.Fatal(err)
	}
	values := make([]any, len(cols))
	dest := make([]any, len(cols))
	for i := range dest {
		dest[i] = &values[i]
	}
	for rows.Next() {
		if err := rows.Scan(dest...); err != nil {
			t.Fatal(err)
		}
		count++
		for _, value := range values {
			bytes += len(fmt.Sprint(value))
		}
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return count, bytes
}

func (d *TestManagementReads) Explain(t *testing.T, read TestManagementRead) string {
	t.Helper()
	return ExplainRead(t, d.Database, read.SQL, read.Args...)
}

// ExplainRead reports the actual plan for a read against the populated fixture.
func ExplainRead(t *testing.T, db database.Database, query string, args ...any) string {
	t.Helper()
	prefix := "EXPLAIN QUERY PLAN "
	if db.GetDriverName() == "postgres" {
		prefix = "EXPLAIN (ANALYZE, BUFFERS) "
	}
	rows, err := db.Query(prefix+query, args...)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	cols, err := rows.Columns()
	if err != nil {
		t.Fatal(err)
	}
	values := make([]any, len(cols))
	dest := make([]any, len(cols))
	for i := range dest {
		dest[i] = &values[i]
	}
	var plan string
	for rows.Next() {
		if err := rows.Scan(dest...); err != nil {
			t.Fatal(err)
		}
		plan += fmt.Sprintln(values...)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	t.Logf("%s plan:\n%s", db.GetDriverName(), plan)
	return plan
}
