//go:build test

package database

import (
	"path/filepath"
	"testing"
	"time"
)

// WI-2121: SQLite exposes its reader and writer pools separately so diagnostics
// and metrics do not report only the reader.
func TestSQLiteNamedPools(t *testing.T) {
	db, err := NewSQLiteDBWithPoolSizes(filepath.Join(t.TempDir(), "named-pools.db"), 4, 2)
	if err != nil {
		t.Fatalf("create database: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })

	pools := db.NamedPools()
	if len(pools) != 2 {
		t.Fatalf("named pools = %+v, want reader and writer", pools)
	}
	byName := map[string]int{}
	for _, pool := range pools {
		if pool.DB == nil {
			t.Fatalf("pool %q has a nil *sql.DB", pool.Name)
		}
		byName[pool.Name] = pool.DB.Stats().MaxOpenConnections
	}
	if byName["reader"] != 4 || byName["writer"] != 2 {
		t.Fatalf("pool sizes = %+v, want reader=4 writer=2", byName)
	}
}

func TestRequestStatsSnapshots(t *testing.T) {
	before := RequestQueryStats()
	ObserveRequestQuerySuccess()
	after := RequestQueryStats()
	if after.Successes != before.Successes+1 {
		t.Fatalf("successes = %d, want %d", after.Successes, before.Successes+1)
	}

	txBefore := RequestTransactionStatsSnapshot()
	ObserveRequestTransaction(25 * time.Millisecond)
	txAfter := RequestTransactionStatsSnapshot()
	if txAfter.Count != txBefore.Count+1 {
		t.Fatalf("transaction count = %d, want %d", txAfter.Count, txBefore.Count+1)
	}
	if txAfter.TotalDurationMs < txBefore.TotalDurationMs+25 {
		t.Fatalf("total duration = %d, want >= %d", txAfter.TotalDurationMs, txBefore.TotalDurationMs+25)
	}
	if txAfter.MaxDurationMs < 25 {
		t.Fatalf("max duration = %d, want >= 25", txAfter.MaxDurationMs)
	}
}
