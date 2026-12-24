//go:build test

package events

import (
	"context"
	"database/sql"
	"sync/atomic"
	"testing"
	"time"

	"windshift/internal/database"
	"windshift/internal/testutils"
)

type writeCountingDB struct {
	database.Database
	writes atomic.Int64
}

func (c *writeCountingDB) Begin() (database.Tx, error) {
	c.writes.Add(1)
	return c.Database.Begin()
}

func (c *writeCountingDB) BeginTx(ctx context.Context, opts *sql.TxOptions) (database.Tx, error) {
	c.writes.Add(1)
	return c.Database.BeginTx(ctx, opts)
}

func (c *writeCountingDB) ExecWrite(query string, args ...any) (sql.Result, error) {
	c.writes.Add(1)
	return c.Database.ExecWrite(query, args...)
}

func (c *writeCountingDB) ExecWriteContext(ctx context.Context, query string, args ...any) (sql.Result, error) {
	c.writes.Add(1)
	return c.Database.ExecWriteContext(ctx, query, args...)
}

// TestIdleEngineWorkersDoNotTouchTheWriteConnection covers WI-1771: with no
// pending deliveries, idle workers must not open claim transactions.
func TestIdleEngineWorkersDoNotTouchTheWriteConnection(t *testing.T) {
	tdb := testutils.CreateTestDB(t, true)
	defer tdb.Close()
	ctx := context.Background()
	counting := &writeCountingDB{Database: tdb.DB}
	engine := NewEngine(counting, DefaultConfig())
	configureConsumer(t, engine.Store(), "projection", "item.changed")

	if created, err := engine.tick(ctx); err != nil || created != 0 {
		t.Fatalf("idle tick() = (%d, %v), want (0, nil)", created, err)
	}
	before := counting.writes.Load()
	for i := 0; i < 8; i++ {
		worked, err := engine.processOne(ctx)
		if err != nil {
			t.Fatalf("idle processOne() error = %v", err)
		}
		if worked {
			t.Fatal("idle processOne() reported work")
		}
	}
	if got := counting.writes.Load(); got != before {
		t.Fatalf("idle workers opened %d write transactions, want 0", got-before)
	}
}

// TestSafetyReconcileSkipsRetiredConsumers covers the prune-before-scan
// ordering: a consumer that goes inactive must leave the engine's cursors
// before the safety scan unions them into its targets, so reconcile does not
// open a writer transaction that inserts nothing for it.
func TestSafetyReconcileSkipsRetiredConsumers(t *testing.T) {
	tdb := testutils.CreateTestDB(t, true)
	defer tdb.Close()
	ctx := context.Background()
	counting := &writeCountingDB{Database: tdb.DB}
	engine := NewEngine(counting, DefaultConfig())
	configureConsumer(t, engine.Store(), "projection", "item.changed")
	appendEvent(t, engine.Store(), NewEvent{
		AggregateType: "item", AggregateID: "1", Type: "item.changed",
		PayloadVersion: 1, OccurredAt: time.Now().UTC(),
		ActorKind: "user", SourceKind: "test", Payload: []byte(`{}`),
	})

	// The first tick records a cursor for the active consumer.
	if _, err := engine.tick(ctx); err != nil {
		t.Fatalf("initial tick() error = %v", err)
	}
	if err := engine.Store().SetConsumerActive(ctx, "projection", false); err != nil {
		t.Fatalf("SetConsumerActive() error = %v", err)
	}

	// Force a safety scan, the path that unions the engine's known cursors into
	// the reconcile targets.
	engine.lastSafetyReconcile = time.Now().Add(-2 * engine.config.SafetyReconcileInterval)
	before := counting.writes.Load()
	if _, err := engine.tick(ctx); err != nil {
		t.Fatalf("safety tick() error = %v", err)
	}
	if got := counting.writes.Load(); got != before {
		t.Fatalf("safety tick opened %d writes for a retired consumer, want 0", got-before)
	}
}
