package database

import (
	"context"
	"database/sql"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func newRoutingTestDB(t *testing.T, readConns int) *SQLiteDB {
	t.Helper()
	db, err := NewDB(filepath.Join(t.TempDir(), "routing.db"), readConns, 1)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return &SQLiteDB{DB: db}
}

// TestReaderPoolRejectsWrites proves the acceptance condition that a write on
// any sampled reader connection fails without changing data. Reader
// connections apply query_only from the DSN, so this holds for every physical
// connection, not just the one opened at startup.
func TestReaderPoolRejectsWrites(t *testing.T) {
	db := newRoutingTestDB(t, 4)
	ctx := context.Background()

	if _, err := db.ExecWrite(`CREATE TABLE routing_probe (id INTEGER PRIMARY KEY, value TEXT NOT NULL)`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecWrite(`INSERT INTO routing_probe (value) VALUES ('kept')`); err != nil {
		t.Fatal(err)
	}

	conns := make([]*sql.Conn, 4)
	for i := range conns {
		conn, err := db.DB.Conn(ctx)
		if err != nil {
			t.Fatalf("open reader %d: %v", i, err)
		}
		conns[i] = conn
	}
	t.Cleanup(func() {
		for _, conn := range conns {
			_ = conn.Close()
		}
	})

	for i, conn := range conns {
		var queryOnly int
		if err := conn.QueryRowContext(ctx, "PRAGMA query_only").Scan(&queryOnly); err != nil {
			t.Fatalf("reader %d query_only: %v", i, err)
		}
		if queryOnly != 1 {
			t.Fatalf("reader %d query_only = %d, want 1", i, queryOnly)
		}

		writes := []struct {
			name  string
			query string
		}{
			{"insert", `INSERT INTO routing_probe (value) VALUES ('bypass')`},
			{"update", `UPDATE routing_probe SET value = 'bypass'`},
			{"delete", `DELETE FROM routing_probe`},
		}
		for _, write := range writes {
			if _, err := conn.ExecContext(ctx, write.query); err == nil {
				t.Fatalf("reader %d accepted %s; writes must not reach the reader pool", i, write.name)
			}
		}
	}

	var rows int
	if err := db.QueryRowWrite(`SELECT COUNT(*) FROM routing_probe WHERE value = 'kept'`).Scan(&rows); err != nil {
		t.Fatal(err)
	}
	if rows != 1 {
		t.Fatalf("probe rows = %d, want the single kept row", rows)
	}
}

// TestReaderReplacementsKeepQueryOnly retires a checked-out reader connection
// and opens a new physical one. The DSN pragma has to apply to the
// replacement; a one-shot startup pragma would leave later connections
// writable. MaxIdleConns=0 forces the pool to close the first connection
// instead of handing it back on release.
func TestReaderReplacementsKeepQueryOnly(t *testing.T) {
	db := newRoutingTestDB(t, 2)
	ctx := context.Background()

	if _, err := db.ExecWrite(`CREATE TABLE replacement_probe (id INTEGER PRIMARY KEY, value TEXT NOT NULL)`); err != nil {
		t.Fatal(err)
	}

	first, err := db.DB.Conn(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var queryOnly int
	if err := first.QueryRowContext(ctx, "PRAGMA query_only").Scan(&queryOnly); err != nil {
		_ = first.Close()
		t.Fatalf("first reader query_only: %v", err)
	}
	if queryOnly != 1 {
		_ = first.Close()
		t.Fatalf("first reader query_only = %d, want 1", queryOnly)
	}

	// Retire the physical connection when it is released so the next checkout
	// has to open a replacement.
	db.DB.SetMaxIdleConns(0)
	if err := first.Close(); err != nil {
		t.Fatal(err)
	}

	replacement, err := db.DB.Conn(ctx)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = replacement.Close() })
	if err := replacement.QueryRowContext(ctx, "PRAGMA query_only").Scan(&queryOnly); err != nil {
		t.Fatalf("replacement query_only: %v", err)
	}
	if queryOnly != 1 {
		t.Fatalf("replacement query_only = %d, want 1", queryOnly)
	}
	if _, err := replacement.ExecContext(ctx, `INSERT INTO replacement_probe (value) VALUES ('bypass')`); err == nil {
		t.Fatal("replacement reader accepted a write")
	}

	var count int
	if err := db.QueryRowWrite(`SELECT COUNT(*) FROM replacement_probe`).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 0 {
		t.Fatalf("rows = %d, want no rows written through the replacement", count)
	}
}

// TestWriterPoolRemainsWritable checks the split: the write pool must not
// inherit query_only from the reader configuration.
func TestWriterPoolRemainsWritable(t *testing.T) {
	db := newRoutingTestDB(t, 2)

	if _, err := db.ExecWrite(`CREATE TABLE writer_probe (id INTEGER PRIMARY KEY, value TEXT NOT NULL)`); err != nil {
		t.Fatalf("write pool rejected a write: %v", err)
	}
	if _, err := db.ExecWrite(`INSERT INTO writer_probe (value) VALUES ('ok')`); err != nil {
		t.Fatalf("write pool rejected an insert: %v", err)
	}
	var value string
	if err := db.QueryRowWrite(`SELECT value FROM writer_probe`).Scan(&value); err != nil {
		t.Fatalf("write pool read: %v", err)
	}
	if value != "ok" {
		t.Fatalf("value = %q, want ok", value)
	}
}

// TestReturningWriteWaitsForWriter occupies the writer connection, checks
// that a reader CTE still completes, and requires an explicit returning write
// to wait instead of slipping onto a reader connection.
func TestReturningWriteWaitsForWriter(t *testing.T) {
	db := newRoutingTestDB(t, 2)
	ctx := context.Background()

	if _, err := db.ExecWrite(`CREATE TABLE path_probe (id INTEGER PRIMARY KEY, value TEXT NOT NULL)`); err != nil {
		t.Fatal(err)
	}

	writer, err := db.writeConn.Conn(ctx)
	if err != nil {
		t.Fatal(err)
	}

	readCtx, readCancel := context.WithTimeout(ctx, 2*time.Second)
	defer readCancel()
	rows, err := db.QueryReadContext(readCtx, `WITH x AS (SELECT 1 AS n) SELECT n FROM x`)
	if err != nil {
		t.Fatalf("reader CTE blocked while the writer was occupied: %v", err)
	}
	if !rows.Next() {
		_ = rows.Close()
		t.Fatalf("reader CTE returned no rows: %v", rows.Err())
	}
	_ = rows.Close()

	writeCtx, writeCancel := context.WithTimeout(ctx, 300*time.Millisecond)
	defer writeCancel()
	err = db.QueryRowWriteContext(writeCtx, `INSERT INTO path_probe (value) VALUES ('row') RETURNING id`).Scan(new(int))
	if err == nil {
		t.Fatal("returning write completed while the writer was occupied; it must not bypass the writer")
	}

	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	doneCtx, doneCancel := context.WithTimeout(ctx, 2*time.Second)
	defer doneCancel()
	var id int
	if err := db.QueryRowWriteContext(doneCtx, `INSERT INTO path_probe (value) VALUES ('row') RETURNING id`).Scan(&id); err != nil {
		t.Fatalf("returning write did not reach the writer after release: %v", err)
	}

	var count int
	if err := db.QueryRowWrite(`SELECT COUNT(*) FROM path_probe`).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 1 {
		t.Fatalf("rows = %d, want the single committed write", count)
	}
}

// TestPlainQueryRejectsWrites proves the ordinary query methods are
// read-only on SQLite: a returning write sent through them fails visibly
// instead of changing data.
func TestPlainQueryRejectsWrites(t *testing.T) {
	db := newRoutingTestDB(t, 2)
	ctx := context.Background()

	if _, err := db.ExecWrite(`CREATE TABLE plain_probe (id INTEGER PRIMARY KEY, value TEXT NOT NULL)`); err != nil {
		t.Fatal(err)
	}

	writes := []struct {
		name string
		call func() error
	}{
		{"QueryRowContext", func() error {
			return db.QueryRowContext(ctx, `INSERT INTO plain_probe (value) VALUES ('plain') RETURNING id`).Scan(new(int))
		}},
		{"QueryContext", func() error {
			rows, err := db.QueryContext(ctx, `UPDATE plain_probe SET value = 'plain' RETURNING id`)
			if err != nil {
				return err
			}
			return rows.Close()
		}},
		{"QueryRow", func() error {
			return db.QueryRow(`DELETE FROM plain_probe RETURNING id`).Scan(new(int))
		}},
	}
	for _, write := range writes {
		err := write.call()
		if err == nil {
			t.Fatalf("%s accepted a write; ordinary queries must be read-only", write.name)
		}
		lower := strings.ToLower(err.Error())
		if !strings.Contains(lower, "readonly") && !strings.Contains(lower, "query_only") {
			t.Fatalf("%s returned an unexpected error: %v", write.name, err)
		}
	}

	var count int
	if err := db.QueryRowWrite(`SELECT COUNT(*) FROM plain_probe`).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 0 {
		t.Fatalf("rows = %d, want no rows changed by rejected writes", count)
	}
}

// TestQueryReadContextUsesReaderPool covers the explicit read path that the
// item list, hierarchy and overview queries use. The single writer connection
// is checked out, so a read that falls back to the writer can only fail with
// the context deadline; reads that reach the reader pool complete.
func TestQueryReadContextUsesReaderPool(t *testing.T) {
	db := newRoutingTestDB(t, 2)

	writer, err := db.writeConn.Conn(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = writer.Close() })

	rowsQuery := "WITH x AS (SELECT 1 AS n) SELECT n FROM x"
	rowQuery := "WITH RECURSIVE tree(n) AS (SELECT 1 UNION ALL SELECT n + 1 FROM tree WHERE n < 5) SELECT max(n) FROM tree"

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()

	rows, err := db.QueryReadContext(ctx, rowsQuery)
	if err != nil {
		t.Fatalf("QueryReadContext did not run on the reader pool: %v", err)
	}
	defer func() { _ = rows.Close() }()
	if !rows.Next() {
		t.Fatalf("QueryReadContext returned no rows: %v", rows.Err())
	}

	var max int
	if err := db.QueryRowReadContext(ctx, rowQuery).Scan(&max); err != nil {
		t.Fatalf("QueryRowReadContext did not run on the reader pool: %v", err)
	}
	if max != 5 {
		t.Fatalf("QueryRowReadContext max = %d, want 5", max)
	}
}

// TestTransactionSeesEarlierWrites guards the transaction contract: the write
// methods run on the transaction, not on a pool connection, so they observe
// rows written earlier in the same transaction.
func TestTransactionSeesEarlierWrites(t *testing.T) {
	db := newRoutingTestDB(t, 2)

	tx, err := db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback() }()

	if _, err := tx.ExecWrite(`CREATE TABLE tx_probe (id INTEGER PRIMARY KEY, value TEXT NOT NULL)`); err != nil {
		t.Fatal(err)
	}
	var id int
	if err := tx.QueryRowWrite(`INSERT INTO tx_probe (value) VALUES ('pending') RETURNING id`).Scan(&id); err != nil {
		t.Fatalf("row-returning write in transaction: %v", err)
	}
	var value string
	if err := tx.QueryRow(`SELECT value FROM tx_probe WHERE id = ?`, id).Scan(&value); err != nil {
		t.Fatalf("read-your-writes in transaction: %v", err)
	}
	if value != "pending" {
		t.Fatalf("value = %q, want pending", value)
	}

	rows, err := tx.QueryWrite(`INSERT INTO tx_probe (value) VALUES ('multi') RETURNING id`)
	if err != nil {
		t.Fatalf("multi-row write in transaction: %v", err)
	}
	defer func() { _ = rows.Close() }()
	var multiID int
	if !rows.Next() {
		t.Fatalf("multi-row write returned no rows: %v", rows.Err())
	}
	if err := rows.Scan(&multiID); err != nil {
		t.Fatal(err)
	}
	if err := tx.QueryRowContext(context.Background(), `SELECT COUNT(*) FROM tx_probe`).Scan(&id); err != nil {
		t.Fatalf("count in transaction: %v", err)
	}
	if id != 2 {
		t.Fatalf("count = %d, want 2", id)
	}
}

// TestInitializeKeepsReaderReadOnly exercises schema initialization through
// the write path and then verifies the reader pool is still read-only
// afterwards.
func TestInitializeKeepsReaderReadOnly(t *testing.T) {
	db := newRoutingTestDB(t, 3)
	if err := db.Initialize(); err != nil {
		t.Fatalf("initialize: %v", err)
	}
	var count int
	if err := db.QueryRow(`SELECT COUNT(*) FROM schema_migrations`).Scan(&count); err != nil {
		t.Fatalf("read after initialize: %v", err)
	}
	if _, err := db.DB.Exec(`INSERT INTO schema_migrations (version, name, checksum) VALUES ('x', 'x', '')`); err == nil {
		t.Fatal("a write through the reader pool must fail")
	}
}
