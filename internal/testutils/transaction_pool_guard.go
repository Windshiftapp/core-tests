package testutils

import (
	"context"
	"database/sql"
	"errors"
	"sync/atomic"

	"windshift/internal/database"
)

// TransactionPoolGuard rejects outer-pool reads while a transaction is owned.
// It leaves statements on the real transaction unchanged.
type TransactionPoolGuard struct {
	database.Database
	active           atomic.Int32
	BeforeTxQuery    func(context.Context, string)
	GuardReadCursors bool
	BeforeBegin      func() error
	Rejected         atomic.Int32
}

var errTransactionPoolRead = errors.New("outer-pool read while another connection is owned")

func (g *TransactionPoolGuard) Begin() (database.Tx, error) {
	return g.BeginTx(context.Background(), nil)
}

func (g *TransactionPoolGuard) BeginTx(ctx context.Context, opts *sql.TxOptions) (database.Tx, error) {
	if g.BeforeBegin != nil {
		if err := g.BeforeBegin(); err != nil {
			return nil, err
		}
	}
	tx, err := g.Database.BeginTx(ctx, opts)
	if err != nil {
		return nil, err
	}
	g.active.Add(1)
	return &guardedTransaction{Tx: tx, guard: g}, nil
}

func (g *TransactionPoolGuard) Query(query string, args ...any) (*sql.Rows, error) {
	return g.QueryContext(context.Background(), query, args...)
}

func (g *TransactionPoolGuard) QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error) {
	if g.poolReadBlocked() {
		g.Rejected.Add(1)
		return nil, errTransactionPoolRead
	}
	return g.Database.QueryContext(ctx, query, args...)
}

func (g *TransactionPoolGuard) QueryRow(query string, args ...any) *sql.Row {
	return g.QueryRowContext(context.Background(), query, args...)
}

func (g *TransactionPoolGuard) QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row {
	if g.poolReadBlocked() {
		g.Rejected.Add(1)
		cancelled, cancel := context.WithCancelCause(ctx)
		cancel(errTransactionPoolRead)
		return g.Database.QueryRowContext(cancelled, query, args...)
	}
	return g.Database.QueryRowContext(ctx, query, args...)
}

func (g *TransactionPoolGuard) poolReadBlocked() bool {
	return g.active.Load() > 0 || g.GuardReadCursors && g.Database.GetDB().Stats().InUse > 0
}

func (g *TransactionPoolGuard) Exec(query string, args ...any) (sql.Result, error) {
	return g.ExecWrite(query, args...)
}

func (g *TransactionPoolGuard) ExecWrite(query string, args ...any) (sql.Result, error) {
	return g.ExecWriteContext(context.Background(), query, args...)
}

func (g *TransactionPoolGuard) ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error) {
	return g.ExecWriteContext(ctx, query, args...)
}

func (g *TransactionPoolGuard) ExecWriteContext(ctx context.Context, query string, args ...any) (sql.Result, error) {
	if g.active.Load() > 0 {
		g.Rejected.Add(1)
		return nil, errTransactionPoolRead
	}
	return g.Database.ExecWriteContext(ctx, query, args...)
}

type guardedTransaction struct {
	database.Tx
	guard *TransactionPoolGuard
	done  atomic.Bool
}

func (tx *guardedTransaction) QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error) {
	if tx.guard.BeforeTxQuery != nil {
		tx.guard.BeforeTxQuery(ctx, query)
	}
	return tx.Tx.QueryContext(ctx, query, args...)
}

func (tx *guardedTransaction) QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row {
	if tx.guard.BeforeTxQuery != nil {
		tx.guard.BeforeTxQuery(ctx, query)
	}
	return tx.Tx.QueryRowContext(ctx, query, args...)
}

func (tx *guardedTransaction) Commit() error {
	err := tx.Tx.Commit()
	if tx.done.CompareAndSwap(false, true) {
		tx.guard.active.Add(-1)
	}
	return err
}

func (tx *guardedTransaction) Rollback() error {
	err := tx.Tx.Rollback()
	if tx.done.CompareAndSwap(false, true) {
		tx.guard.active.Add(-1)
	}
	return err
}
