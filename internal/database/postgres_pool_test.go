//go:build test

package database_test

import (
	"slices"
	"testing"

	"windshift/internal/testutils"
)

func TestPostgresReusesConnectionsAcrossBursts(t *testing.T) {
	t.Parallel()
	if !testutils.IsPostgres() {
		t.Skip("requires PostgreSQL backend sessions")
	}

	const size = 4
	db := testutils.CreateTestDBWithReadConns(t, true, size)
	pool := db.GetDB()
	if got := pool.Stats().MaxOpenConnections; got != size {
		t.Fatalf("pool limit = %d, want %d", got, size)
	}
	burst := func() []int {
		var backends []int
		for range size {
			conn, err := pool.Conn(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = conn.Close() }()
			var pid int
			if err := conn.QueryRowContext(t.Context(), "SELECT pg_backend_pid()").Scan(&pid); err != nil {
				t.Fatal(err)
			}
			backends = append(backends, pid)
		}
		slices.Sort(backends)
		return backends
	}

	first, second := burst(), burst()
	if !slices.Equal(first, second) {
		t.Fatalf("PostgreSQL sessions changed between bursts: %v → %v", first, second)
	}
}
