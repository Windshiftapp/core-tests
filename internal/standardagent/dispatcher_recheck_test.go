//go:build test

package standardagent

import (
	"context"
	"database/sql"
	"slices"
	"strings"
	"sync"
	"testing"

	"windshift/internal/database"
	"windshift/internal/models"
	"windshift/internal/repository"
)

// standardQueueQueryCounter classifies the queries the dispatcher issues so
// tests can assert the worker-exit recheck targets one queue key instead of
// scanning the whole agent_runs table.
type standardQueueQueryCounter struct {
	database.Database
	mu            sync.Mutex
	unscopedReads int
	stateChecks   [][]any
}

func (db *standardQueueQueryCounter) QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error) {
	db.classify(query, args)
	return db.Database.QueryContext(ctx, query, args...)
}

func (db *standardQueueQueryCounter) QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row {
	db.classify(query, args)
	return db.Database.QueryRowContext(ctx, query, args...)
}

func (db *standardQueueQueryCounter) classify(query string, args []any) {
	compact := strings.Join(strings.Fields(query), " ")
	if !strings.Contains(compact, "FROM agent_runs") {
		return
	}
	db.mu.Lock()
	defer db.mu.Unlock()
	if !strings.Contains(compact, "binding_id = ? AND item_id = ?") {
		db.unscopedReads++
		return
	}
	if slices.Contains(args, models.AgentRunStatusQueued) && slices.Contains(args, models.AgentRunStatusRunning) {
		db.stateChecks = append(db.stateChecks, slices.Clone(args))
	}
}

func TestDispatcherWorkerExitRecheckTargetsQueueKey(t *testing.T) {
	t.Parallel()
	counter := &standardQueueQueryCounter{}
	dispatcher, _, _, _, itemID := newStandardRuntimeWithDB(t, fixedResolver{client: finalAnswerClient{answer: "done"}},
		func(db database.Database) database.Database {
			counter.Database = db
			return counter
		})

	// No queued run: the drain claims nothing, exits, and runs the recheck once.
	key := repository.StandardQueueKey{BindingID: 71, ItemID: itemID}
	dispatcher.kick(key)
	dispatcher.wg.Wait()

	counter.mu.Lock()
	defer counter.mu.Unlock()
	if counter.unscopedReads != 0 {
		t.Fatalf("worker issued %d unscoped agent_runs reads, want 0", counter.unscopedReads)
	}
	want := []any{models.AgentRunStatusQueued, models.AgentRunStatusRunning, models.JobKindStandardAgent, key.BindingID, key.ItemID}
	if len(counter.stateChecks) != 1 || !slices.Equal(counter.stateChecks[0], want) {
		t.Fatalf("worker exit queue state checks = %v, want one check with %v", counter.stateChecks, want)
	}
}
