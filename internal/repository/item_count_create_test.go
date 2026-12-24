//go:build test

package repository

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"testing"
	"time"

	"windshift/internal/database"
	"windshift/internal/models"
	"windshift/internal/testutils"
)

func workspaceListParams(id int) ItemListParams {
	return ItemListParams{WorkspaceIDs: []int{id}, Filters: ItemFilters{WorkspaceID: &id}, Pagination: PaginationParams{Limit: 10}}
}

func workspaceCountEntry(db database.Database, id int) itemListCountCacheEntry {
	itemListCountCache.Lock()
	defer itemListCountCache.Unlock()
	if entry := itemListCountCache.entries[itemListCountCacheKey(db, id)]; entry != nil {
		return *entry
	}
	return itemListCountCacheEntry{}
}

func expireWorkspaceCount(db database.Database, id int) {
	key := itemListCountCacheKey(db, id)
	itemListCountCache.Lock()
	defer itemListCountCache.Unlock()
	if entry := itemListCountCache.entries[key]; entry != nil {
		entry.loadedAt = time.Now().Add(-itemListCountCacheTTL - time.Second)
	}
}

func TestWorkspaceCountAfterCreate(t *testing.T) {
	isolateItemListCountCache(t)
	tdb := testutils.CreateTestDB(t, true)
	t.Cleanup(func() { _ = tdb.Close() })
	seed := tdb.SeedTestData(t)
	id := seed.WorkspaceID
	local := testutils.CountQueries(tdb.GetDatabase())
	peer := testutils.CountQueries(tdb.GetDatabase())
	check := func(db database.Database, params ItemListParams, want int) {
		t.Helper()
		page, err := NewItemRepository(db).FindIDPageContext(t.Context(), params)
		if err != nil || page.Total != want || len(page.IDs) != want {
			t.Fatalf("page = %+v, error = %v, want %d", page, err, want)
		}
	}
	params := workspaceListParams(id)
	check(local, params, 0)
	check(peer, params, 0)
	initial := workspaceCountEntry(local, id)
	repo := NewItemRepository(local)
	item := &models.Item{WorkspaceID: id, Title: "New", StatusID: &seed.StatusID}
	rollback := errors.New("roll back")
	if _, err := repo.CreateWithRetry(t.Context(), item, func(database.Tx, int) error { return rollback }); !errors.Is(err, rollback) {
		t.Fatalf("create: %v", err)
	}
	check(local, params, 0)
	for i := 1; i <= 3; i++ {
		if _, err := repo.CreateWithRetry(t.Context(), item, nil); err != nil {
			t.Fatal(err)
		}
		check(local, params, i)
	}
	if scans := local.CountQueriesContaining("SELECT COUNT(*) FROM items WHERE workspace_id"); scans != 1 {
		t.Errorf("warm creates executed %d exact scans, want 1 including initial load", scans)
	}
	if workspaceCountEntry(local, id).loadedAt != initial.loadedAt {
		t.Error("local creates extended the original freshness window")
	}
	denied := params
	denied.WorkspaceIDs = []int{id + 1}
	check(local, denied, 0)
	check(local, filteredListParams(id, seed.StatusID+1000, 10), 0)
	if _, err := NewItemRepository(peer).CreateWithRetry(t.Context(), item, nil); err != nil {
		t.Fatal(err)
	}
	expireWorkspaceCount(local, id)
	expireWorkspaceCount(peer, id)
	check(local, params, 4)
	check(peer, params, 4)
}

type countCommitDB struct {
	database.Database
	afterCommit func()
}

type countCommitTx struct {
	database.Tx
	db *countCommitDB
}

func (db *countCommitDB) BeginTx(ctx context.Context, opts *sql.TxOptions) (database.Tx, error) {
	tx, err := db.Database.BeginTx(ctx, opts)
	if err != nil {
		return nil, err
	}
	return &countCommitTx{tx, db}, nil
}

func (tx *countCommitTx) Commit() error {
	if err := tx.Tx.Commit(); err != nil {
		return err
	}
	if hook := tx.db.afterCommit; hook != nil {
		tx.db.afterCommit = nil
		hook()
	}
	return nil
}

func TestWorkspaceCountCreateOverlappingCommit(t *testing.T) {
	for _, reload := range []bool{false, true} {
		t.Run(fmt.Sprintf("reload=%t", reload), func(t *testing.T) {
			isolateItemListCountCache(t)
			tdb := testutils.CreateTestDB(t, true)
			t.Cleanup(func() { _ = tdb.Close() })
			id := tdb.SeedTestData(t).WorkspaceID
			db := &countCommitDB{Database: tdb.GetDatabase()}
			repo := NewItemRepository(db)
			check := func(want int) {
				t.Helper()
				page, err := repo.FindIDPageContext(t.Context(), workspaceListParams(id))
				if err != nil || page.Total != want || len(page.IDs) != want {
					t.Fatalf("page = %+v, error = %v, want %d", page, err, want)
				}
			}
			create := func(title string) {
				t.Helper()
				if _, err := repo.CreateWithRetry(t.Context(), &models.Item{WorkspaceID: id, Title: title}, nil); err != nil {
					t.Fatal(err)
				}
			}
			check(0)
			db.afterCommit = func() {
				create("Second commit completes first")
				if reload {
					InvalidateItemListCountCache(db, id)
					check(2)
				}
			}
			create("First commit")
			check(2)
		})
	}
}

func TestWorkspaceCountCreateDuringColdLoadAndSweep(t *testing.T) {
	isolateItemListCountCache(t)
	tdb := testutils.CreateTestDB(t, true)
	t.Cleanup(func() { _ = tdb.Close() })
	id := tdb.SeedTestData(t).WorkspaceID
	db := &blockingItemCountDB{Database: tdb.GetDatabase(), started: make(chan struct{}), release: make(chan struct{})}
	t.Cleanup(func() {
		select {
		case <-db.release:
		default:
			close(db.release)
		}
	})
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	result := make(chan itemCountResult, 1)
	go func() {
		n, err := cachedItemListCount(ctx, db, id, `SELECT 0`)
		result <- itemCountResult{count: n, err: err}
	}()
	waitItemCountSignal(t, ctx, db.started, "cold count")
	repo := NewItemRepository(db)
	if _, err := repo.CreateWithRetry(ctx, &models.Item{WorkspaceID: id, Title: "Overlapping create"}, nil); err != nil {
		t.Fatal(err)
	}
	itemListCountCache.Lock()
	itemListCountCache.lastSweep = time.Time{}
	sweepItemListCountCacheLocked(time.Now())
	itemListCountCache.Unlock()
	close(db.release)
	if got := waitItemCountResult(t, ctx, result, "old count"); got.err != nil || got.count != 0 {
		t.Fatalf("overlapping read: %+v", got)
	}
	page, err := repo.FindIDPageContext(ctx, workspaceListParams(id))
	if err != nil || page.Total != 1 || len(page.IDs) != 1 {
		t.Fatalf("post-commit page = %+v, error = %v, want 1", page, err)
	}
}

func countProcessCPU(t *testing.T, pid int) float64 {
	t.Helper()
	out, err := exec.Command("ps", "-o", "time=", "-p", strconv.Itoa(pid)).Output()
	if err != nil {
		t.Fatal(err)
	}
	var mins int
	var seconds float64
	if _, err := fmt.Sscanf(strings.TrimSpace(string(out)), "%d:%f", &mins, &seconds); err != nil {
		t.Fatalf("parse process CPU time %q: %v", out, err)
	}
	return float64(mins*60) + seconds
}

// TestWorkspaceCountMixedLoad measures only the exact-count part of list reads.
// Run alone on macOS with a local DB so ps can measure the database process.
func TestWorkspaceCountMixedLoad(t *testing.T) {
	if os.Getenv("WINDSHIFT_COUNT_PROFILE") != "1" {
		t.Skip("opt in with WINDSHIFT_COUNT_PROFILE=1")
	}
	isolateItemListCountCache(t)
	tdb := testutils.CreateTestDB(t, true)
	t.Cleanup(func() { _ = tdb.Close() })
	seed := tdb.SeedTestData(t)
	db := testutils.CountQueries(tdb.GetDatabase())
	const size, rounds, readers, calibration = 50000, 60, 50, 200
	id := seed.WorkspaceID
	insertBulkItems(t, db, id, seed.StatusID, size)
	repo := NewItemRepository(db)
	plan := repo.buildItemListPagePlan(workspaceListParams(id), "", "", nil)
	if plan.workspaceCountID != id {
		t.Fatal("expected direct workspace count")
	}
	pid := os.Getpid()
	if db.GetDriverName() == "postgres" {
		db.GetDB().SetMaxOpenConns(1)
		if err := db.QueryRow("SELECT pg_backend_pid()").Scan(&pid); err != nil {
			t.Fatal(err)
		}
	}
	startCPU := countProcessCPU(t, pid)
	for range calibration {
		var n int
		if err := db.Database.QueryRowReadContext(t.Context(), plan.countQuery, plan.countArgs...).Scan(&n); err != nil || n != size {
			t.Fatalf("calibration result = %d, %v", n, err)
		}
	}
	cpuMS := (countProcessCPU(t, pid) - startCPU) * 1000 / calibration
	read := func() itemCountResult {
		n, err := cachedItemListCount(t.Context(), db, id, plan.countQuery, plan.countArgs...)
		return itemCountResult{count: n, err: err}
	}
	if got := read(); got.err != nil || got.count != size {
		t.Fatalf("cold count: %+v", got)
	}
	scans := func() int { return db.CountQueriesContaining(plan.countQuery) }
	var mutations, ttl int
	tick := time.NewTicker(80 * time.Millisecond)
	defer tick.Stop()
	results := make(chan itemCountResult, readers)
	for i := 1; i <= rounds; i++ {
		<-tick.C
		if _, err := repo.CreateWithRetry(t.Context(), &models.Item{WorkspaceID: id, Title: "Mixed"}, nil); err != nil {
			t.Fatal(err)
		}
		entry := workspaceCountEntry(db, id)
		before := scans()
		for range readers {
			go func() { results <- read() }()
		}
		for range readers {
			if got := <-results; got.err != nil || got.count != size+i {
				t.Fatalf("round %d: %+v", i, got)
			}
		}
		if entry.loadedAt.IsZero() {
			mutations += scans() - before
		} else {
			ttl += scans() - before
		}
	}
	t.Logf("%s: %d creates / %d reads, SQL=%d (cold=1, mutation=%d, TTL=%d), calibrated CPU=%.3f ms/count, estimated %.3f us/read excluding cold", db.GetDriverName(), rounds, rounds*readers, scans(), mutations, ttl, cpuMS, cpuMS*1000*float64(ttl+mutations)/(rounds*readers))
}
