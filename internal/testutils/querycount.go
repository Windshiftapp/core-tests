//go:build test

package testutils

import (
	"context"
	"database/sql"
	"strings"
	"sync"
	"sync/atomic"

	"windshift/internal/database"
)

// QueryCountingDB wraps a database.Database and records read queries issued
// through it. Tests use it to assert that a batched path issues a constant
// number of queries as its input grows, and to prove a specific per-row query
// is gone. CountStatements also records writes separately.
type QueryCountingDB struct {
	database.Database
	queries atomic.Int64
	mu      sync.Mutex
	texts   []string
	// countTx also records reads issued through transactions begun by this
	// wrapper. Off by default so existing guards keep measuring top-level reads.
	countTx     bool
	countWrites bool
	writes      []string
}

// CountQueries wraps db so Query, QueryRow, QueryContext and QueryRowContext
// calls are counted and recorded. Reads issued through a transaction are not
// counted; use CountQueriesWithTransactions for those.
func CountQueries(db database.Database) *QueryCountingDB {
	return &QueryCountingDB{Database: db}
}

// CountQueriesWithTransactions additionally records reads issued through
// transactions begun by the wrapper, so a guard can see locked reads.
func CountQueriesWithTransactions(db database.Database) *QueryCountingDB {
	return &QueryCountingDB{Database: db, countTx: true}
}

// CountStatements records reads and writes, including transactional DML with RETURNING.
func CountStatements(db database.Database) *QueryCountingDB {
	return &QueryCountingDB{Database: db, countTx: true, countWrites: true}
}

func (c *QueryCountingDB) WriteTexts() []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]string(nil), c.writes...)
}

func (c *QueryCountingDB) recordWrite(query string) {
	// Exec also carries PostgreSQL advisory-lock SELECTs. Classify by SQL,
	// not by which connection the caller used.
	if c.countWrites {
		c.record(query)
	}
}

// Queries returns the number of read queries issued so far.
func (c *QueryCountingDB) Queries() int64 { return c.queries.Load() }

// QueryTexts returns the SQL text of every read query issued so far.
func (c *QueryCountingDB) QueryTexts() []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]string(nil), c.texts...)
}

// CountQueriesContaining returns how many recorded queries contain substr.
func (c *QueryCountingDB) CountQueriesContaining(substr string) int {
	c.mu.Lock()
	defer c.mu.Unlock()
	count := 0
	for _, text := range c.texts {
		if strings.Contains(text, substr) {
			count++
		}
	}
	return count
}

// ResetQueries zeroes the counter and drops the recorded texts, so a test can
// measure one call at a time.
func (c *QueryCountingDB) ResetQueries() {
	c.mu.Lock()
	c.texts = nil
	c.writes = nil
	c.mu.Unlock()
	c.queries.Store(0)
}

func (c *QueryCountingDB) record(query string) {
	if c.countWrites && !isReadStatement(query) {
		c.mu.Lock()
		c.writes = append(c.writes, query)
		c.mu.Unlock()
		return
	}
	c.queries.Add(1)
	c.mu.Lock()
	c.texts = append(c.texts, query)
	c.mu.Unlock()
}

func (c *QueryCountingDB) Exec(q string, args ...any) (sql.Result, error) {
	c.recordWrite(q)
	return c.Database.Exec(q, args...)
}

func (c *QueryCountingDB) ExecContext(ctx context.Context, q string, args ...any) (sql.Result, error) {
	c.recordWrite(q)
	return c.Database.ExecContext(ctx, q, args...)
}

func (c *QueryCountingDB) ExecWrite(q string, args ...any) (sql.Result, error) {
	c.recordWrite(q)
	return c.Database.ExecWrite(q, args...)
}

func (c *QueryCountingDB) ExecWriteContext(ctx context.Context, q string, args ...any) (sql.Result, error) {
	c.recordWrite(q)
	return c.Database.ExecWriteContext(ctx, q, args...)
}

func (c *QueryCountingDB) QueryWrite(q string, args ...any) (*sql.Rows, error) {
	c.recordWrite(q)
	return c.Database.QueryWrite(q, args...)
}

func (c *QueryCountingDB) QueryWriteContext(ctx context.Context, q string, args ...any) (*sql.Rows, error) {
	c.recordWrite(q)
	return c.Database.QueryWriteContext(ctx, q, args...)
}

func (c *QueryCountingDB) QueryRowWrite(q string, args ...any) *sql.Row {
	c.recordWrite(q)
	return c.Database.QueryRowWrite(q, args...)
}

func (c *QueryCountingDB) QueryRowWriteContext(ctx context.Context, q string, args ...any) *sql.Row {
	c.recordWrite(q)
	return c.Database.QueryRowWriteContext(ctx, q, args...)
}

func (c *QueryCountingDB) Query(query string, args ...any) (*sql.Rows, error) {
	c.record(query)
	return c.Database.Query(query, args...)
}

func (c *QueryCountingDB) QueryRow(query string, args ...any) *sql.Row {
	c.record(query)
	return c.Database.QueryRow(query, args...)
}

func (c *QueryCountingDB) QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error) {
	c.record(query)
	return c.Database.QueryContext(ctx, query, args...)
}

func (c *QueryCountingDB) QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row {
	c.record(query)
	return c.Database.QueryRowContext(ctx, query, args...)
}

func (c *QueryCountingDB) QueryReadContext(ctx context.Context, query string, args ...any) (*sql.Rows, error) {
	c.record(query)
	return c.Database.QueryReadContext(ctx, query, args...)
}

func (c *QueryCountingDB) QueryRowReadContext(ctx context.Context, query string, args ...any) *sql.Row {
	c.record(query)
	return c.Database.QueryRowReadContext(ctx, query, args...)
}

// Begin wraps transaction reads when transaction counting is enabled.
func (c *QueryCountingDB) Begin() (database.Tx, error) {
	tx, err := c.Database.Begin()
	if err != nil {
		return nil, err
	}
	if !c.countTx {
		return tx, nil
	}
	return &queryCountingTx{Tx: tx, counter: c}, nil
}

// BeginTx wraps transaction reads when transaction counting is enabled.
func (c *QueryCountingDB) BeginTx(ctx context.Context, opts *sql.TxOptions) (database.Tx, error) {
	tx, err := c.Database.BeginTx(ctx, opts)
	if err != nil {
		return nil, err
	}
	if !c.countTx {
		return tx, nil
	}
	return &queryCountingTx{Tx: tx, counter: c}, nil
}

type queryCountingTx struct {
	database.Tx
	counter *QueryCountingDB
}

func (t *queryCountingTx) Exec(q string, args ...any) (sql.Result, error) {
	t.counter.recordWrite(q)
	return t.Tx.Exec(q, args...)
}

func (t *queryCountingTx) ExecContext(ctx context.Context, q string, args ...any) (sql.Result, error) {
	t.counter.recordWrite(q)
	return t.Tx.ExecContext(ctx, q, args...)
}

func (t *queryCountingTx) ExecWrite(q string, args ...any) (sql.Result, error) {
	t.counter.recordWrite(q)
	return t.Tx.ExecWrite(q, args...)
}

func (t *queryCountingTx) ExecWriteContext(ctx context.Context, q string, args ...any) (sql.Result, error) {
	t.counter.recordWrite(q)
	return t.Tx.ExecWriteContext(ctx, q, args...)
}

func (t *queryCountingTx) QueryWrite(q string, args ...any) (*sql.Rows, error) {
	t.counter.recordWrite(q)
	return t.Tx.QueryWrite(q, args...)
}

func (t *queryCountingTx) QueryWriteContext(ctx context.Context, q string, args ...any) (*sql.Rows, error) {
	t.counter.recordWrite(q)
	return t.Tx.QueryWriteContext(ctx, q, args...)
}

func (t *queryCountingTx) QueryRowWrite(q string, args ...any) *sql.Row {
	t.counter.recordWrite(q)
	return t.Tx.QueryRowWrite(q, args...)
}

func (t *queryCountingTx) QueryRowWriteContext(ctx context.Context, q string, args ...any) *sql.Row {
	t.counter.recordWrite(q)
	return t.Tx.QueryRowWriteContext(ctx, q, args...)
}

// isReadStatement reports whether the first keyword selects rows. Transaction
// wrappers see INSERT ... RETURNING through Query too, and those are writes.
func isReadStatement(query string) bool {
	upper := strings.ToUpper(strings.TrimSpace(query))
	return strings.HasPrefix(upper, "SELECT") || strings.HasPrefix(upper, "WITH")
}

func (t *queryCountingTx) Query(query string, args ...any) (*sql.Rows, error) {
	if t.counter.countWrites || isReadStatement(query) {
		t.counter.record(query)
	}
	return t.Tx.Query(query, args...)
}

func (t *queryCountingTx) QueryRow(query string, args ...any) *sql.Row {
	if t.counter.countWrites || isReadStatement(query) {
		t.counter.record(query)
	}
	return t.Tx.QueryRow(query, args...)
}

func (t *queryCountingTx) QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error) {
	if t.counter.countWrites || isReadStatement(query) {
		t.counter.record(query)
	}
	return t.Tx.QueryContext(ctx, query, args...)
}

func (t *queryCountingTx) QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row {
	if t.counter.countWrites || isReadStatement(query) {
		t.counter.record(query)
	}
	return t.Tx.QueryRowContext(ctx, query, args...)
}
