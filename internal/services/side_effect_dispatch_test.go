//go:build test

package services

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"windshift/internal/database"
	"windshift/internal/itemevents"
	"windshift/internal/models"
	"windshift/internal/repository"
	"windshift/internal/sideeffects"
	"windshift/internal/testutils"
)

// factCapturingEffects records canonical facts staged by a real transaction
// owner and separates published from discarded candidates.
type factCapturingEffects struct {
	staged    []sideeffects.Candidate
	published []sideeffects.Candidate
	discarded int
}

func (c *factCapturingEffects) Publish() { c.published = append(c.published, c.staged...) }
func (c *factCapturingEffects) Discard() { c.discarded++ }
func (c *factCapturingEffects) StageFact(candidate sideeffects.Candidate) {
	c.staged = append(c.staged, candidate)
}

func drainDispatcher(t *testing.T, dispatcher *SideEffectDispatcher) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	dispatcher.Shutdown(ctx)
	if stats := dispatcher.Stats(); ctx.Err() != nil || stats.ShutdownDiscarded != 0 {
		t.Fatalf("dispatcher failed to drain: %v, stats: %+v", ctx.Err(), stats)
	}
}

// TestCommentServicePublishesCanonicalFactOnCommit reproduces the review case:
// a normal comment created through CommentService (which uses Begin/Commit
// directly) must stage and publish its canonical fact.
func TestCommentServicePublishesCanonicalFactOnCommit(t *testing.T) {
	tdb := testutils.CreateTestDB(t, true)
	t.Cleanup(func() { _ = tdb.Close() })
	data := tdb.SeedTestData(t)
	db := tdb.GetDatabase()
	itemID, err := CreateItem(db, ItemCreationParams{
		WorkspaceID: data.WorkspaceID,
		Title:       "comment target item",
		StatusID:    &data.StatusID,
		CreatorID:   &data.UserID,
	})
	if err != nil {
		t.Fatalf("create item: %v", err)
	}

	stager := &factCapturingEffects{}
	database.SetTxEffectsFactory(func() database.TxEffects { return stager })
	t.Cleanup(func() { database.SetTxEffectsFactory(nil) })

	service := NewCommentService(db)
	if _, err := service.Create(CreateCommentParams{
		ItemID: int(itemID), AuthorID: data.UserID, ActorUserID: data.UserID, Content: "hello",
	}); err != nil {
		t.Fatalf("Create: %v", err)
	}
	if len(stager.published) != 1 {
		t.Fatalf("published facts = %d, want 1 (staged=%d)", len(stager.published), len(stager.staged))
	}
	if stager.published[0].EventType != itemevents.CommentCreated {
		t.Fatalf("published fact = %q, want %s", stager.published[0].EventType, itemevents.CommentCreated)
	}
}

// TestSideEffectDispatcherRunsCanonicalAutomationWithoutFrozenTargets proves a
// committed canonical fact drives the shared automation lane directly, binding
// the action's immutable revision, without materializing action_event_batches
// or action_event_targets rows.
func TestSideEffectDispatcherRunsCanonicalAutomationWithoutFrozenTargets(t *testing.T) {
	tdb := testutils.CreateTestDB(t, true)
	t.Cleanup(func() { _ = tdb.Close() })
	data := tdb.SeedTestData(t)
	db := tdb.GetDatabase()
	itemID64, err := CreateItem(db, ItemCreationParams{
		WorkspaceID: data.WorkspaceID,
		Title:       "memory target item",
		StatusID:    &data.StatusID,
		CreatorID:   &data.UserID,
	})
	if err != nil {
		t.Fatalf("create item: %v", err)
	}
	itemID := int(itemID64)

	repo := repository.NewActionRepository(db)
	actionID := createDurableTestAction(t, repo, data.WorkspaceID, "memory", models.ActionTriggerItemCreated)

	actions := NewActionService(db, DefaultActionServiceConfig(), nil)
	t.Cleanup(actions.Stop)
	actions.InvalidateWorkspaceCache(data.WorkspaceID)
	assetActions := NewAssetActionService(db, DefaultActionServiceConfig(), nil)
	t.Cleanup(assetActions.Stop)

	// A bare notification service is enough: the dispatcher only stages into
	// its lane, which this test leaves nil.
	dispatcher, err := NewSideEffectDispatcher(db, &NotificationService{}, actions, assetActions, DefaultSideEffectBudget())
	if err != nil {
		t.Fatalf("NewSideEffectDispatcher: %v", err)
	}
	dispatcher.Start(context.Background())
	t.Cleanup(func() { dispatcher.Shutdown(context.Background()) })

	fact := durableCreatedEvent(t, 41, "memory-created-41", data.WorkspaceID, itemID, data.UserID)
	payload, err := json.Marshal(fact)
	if err != nil {
		t.Fatalf("marshal fact: %v", err)
	}

	effects := dispatcher.NewTransactionEffects()
	stager, ok := effects.(sideeffects.FactStager)
	if !ok {
		t.Fatal("transaction effects do not implement sideeffects.FactStager")
	}
	stager.StageFact(sideeffects.Candidate{
		EventType: fact.Type, Key: fact.Key, Payload: payload,
	})
	effects.Publish()

	drainDispatcher(t, dispatcher)
	var executionCount int
	if err := db.QueryRow(`SELECT COUNT(*) FROM action_execution_logs WHERE durable_event_key = ? AND action_id = ?`, fact.Key, actionID).Scan(&executionCount); err != nil {
		t.Fatalf("count executions: %v", err)
	}
	if executionCount != 1 {
		stats := dispatcher.Stats()
		t.Fatalf("execution logs = %d, want 1 (lane stats: %+v)", executionCount, stats)
	}

	var batches, targets int
	if err := db.QueryRow(`SELECT COUNT(*) FROM action_event_batches WHERE event_key = ?`, fact.Key).Scan(&batches); err != nil {
		t.Fatalf("count batches: %v", err)
	}
	if err := db.QueryRow(`SELECT COUNT(*) FROM action_event_targets WHERE event_key = ?`, fact.Key).Scan(&targets); err != nil {
		t.Fatalf("count targets: %v", err)
	}
	if batches != 0 || targets != 0 {
		t.Fatalf("memory lane materialized frozen state: batches=%d targets=%d, want 0/0", batches, targets)
	}
}

// TestSideEffectDispatcherExecutesDistinctSLAOccurrences proves two eligible
// warnings for one item/action both execute, with distinct idempotency keys.
func TestSideEffectDispatcherExecutesDistinctSLAOccurrences(t *testing.T) {
	tdb := testutils.CreateTestDB(t, true)
	t.Cleanup(func() { _ = tdb.Close() })
	data := tdb.SeedTestData(t)
	db := tdb.GetDatabase()
	itemID64, err := CreateItem(db, ItemCreationParams{
		WorkspaceID: data.WorkspaceID,
		Title:       "sla target item",
		StatusID:    &data.StatusID,
		CreatorID:   &data.UserID,
	})
	if err != nil {
		t.Fatalf("create item: %v", err)
	}
	itemID := int(itemID64)

	var metricID int
	if err := db.QueryRowWrite(`INSERT INTO sla_metrics (workspace_id, name, is_active) VALUES (?, 'First response', true) RETURNING id`, data.WorkspaceID).Scan(&metricID); err != nil {
		t.Fatalf("insert metric: %v", err)
	}

	repo := repository.NewActionRepository(db)
	actionID := createDurableTestAction(t, repo, data.WorkspaceID, "sla", models.ActionTriggerSLAWarning)

	actions := NewActionService(db, DefaultActionServiceConfig(), nil)
	t.Cleanup(actions.Stop)
	actions.InvalidateWorkspaceCache(data.WorkspaceID)
	assetActions := NewAssetActionService(db, DefaultActionServiceConfig(), nil)
	t.Cleanup(assetActions.Stop)

	dispatcher, err := NewSideEffectDispatcher(db, &NotificationService{}, actions, assetActions, DefaultSideEffectBudget())
	if err != nil {
		t.Fatalf("NewSideEffectDispatcher: %v", err)
	}
	dispatcher.Start(context.Background())
	t.Cleanup(func() { dispatcher.Shutdown(context.Background()) })

	effects := dispatcher.NewTransactionEffects()
	for _, threshold := range []string{"50pct", "75pct"} {
		effects.(slaOccurrenceStager).StageSLAOccurrence(SLAOccurrence{
			EventType: models.EventSLAWarning, Trigger: string(models.ActionTriggerSLAWarning),
			WorkspaceID: data.WorkspaceID,
			CycleID:     42, ItemID: itemID, MetricID: metricID, ThresholdKey: threshold,
			ElapsedMs: 4_000_000, GoalDurationMs: 3_600_000,
		})
	}
	effects.Publish()

	drainDispatcher(t, dispatcher)
	var count, distinct int
	if err := db.QueryRow(`SELECT COUNT(*), COUNT(DISTINCT durable_event_key) FROM action_execution_logs WHERE action_id = ?`, actionID).Scan(&count, &distinct); err != nil {
		t.Fatalf("count executions: %v", err)
	}
	if count != 2 || distinct != 2 {
		t.Fatalf("executions = %d distinct keys = %d, want 2/2", count, distinct)
	}
}

// TestSideEffectDispatcherExecutesRearmedBreachTwice proves a re-goaled cycle
// that breaches at two deadlines executes twice, while a duplicate observation
// of one deadline stays deduplicated.
func TestSideEffectDispatcherExecutesRearmedBreachTwice(t *testing.T) {
	tdb := testutils.CreateTestDB(t, true)
	t.Cleanup(func() { _ = tdb.Close() })
	data := tdb.SeedTestData(t)
	db := tdb.GetDatabase()
	itemID64, err := CreateItem(db, ItemCreationParams{
		WorkspaceID: data.WorkspaceID,
		Title:       "re-goal target item",
		StatusID:    &data.StatusID,
		CreatorID:   &data.UserID,
	})
	if err != nil {
		t.Fatalf("create item: %v", err)
	}
	itemID := int(itemID64)

	var metricID int
	if err := db.QueryRowWrite(`INSERT INTO sla_metrics (workspace_id, name, is_active) VALUES (?, 'Resolution', true) RETURNING id`, data.WorkspaceID).Scan(&metricID); err != nil {
		t.Fatalf("insert metric: %v", err)
	}

	repo := repository.NewActionRepository(db)
	actionID := createDurableTestAction(t, repo, data.WorkspaceID, "breach", models.ActionTriggerSLABreached)

	actions := NewActionService(db, DefaultActionServiceConfig(), nil)
	t.Cleanup(actions.Stop)
	actions.InvalidateWorkspaceCache(data.WorkspaceID)
	assetActions := NewAssetActionService(db, DefaultActionServiceConfig(), nil)
	t.Cleanup(assetActions.Stop)

	dispatcher, err := NewSideEffectDispatcher(db, &NotificationService{}, actions, assetActions, DefaultSideEffectBudget())
	if err != nil {
		t.Fatalf("NewSideEffectDispatcher: %v", err)
	}
	dispatcher.Start(context.Background())
	t.Cleanup(func() { dispatcher.Shutdown(context.Background()) })

	first := time.Date(2025, 1, 8, 13, 0, 0, 0, time.UTC)
	second := first.Add(2 * time.Hour)
	occurrence := func(firedAt time.Time) SLAOccurrence {
		return SLAOccurrence{
			EventType: models.EventSLABreached, Trigger: string(models.ActionTriggerSLABreached),
			WorkspaceID: data.WorkspaceID, CycleID: 42, ItemID: itemID, MetricID: metricID,
			FiredAt: firedAt, ElapsedMs: 4_000_000, GoalDurationMs: 3_600_000,
		}
	}

	effects := dispatcher.NewTransactionEffects()
	stager := effects.(slaOccurrenceStager)
	stager.StageSLAOccurrence(occurrence(first))
	stager.StageSLAOccurrence(occurrence(second))
	stager.StageSLAOccurrence(occurrence(first)) // duplicate of the first deadline
	effects.Publish()

	drainDispatcher(t, dispatcher)
	var count, distinct int
	if err := db.QueryRow(`SELECT COUNT(*), COUNT(DISTINCT durable_event_key) FROM action_execution_logs WHERE action_id = ?`, actionID).Scan(&count, &distinct); err != nil {
		t.Fatalf("count executions: %v", err)
	}
	if count != 2 || distinct != 2 {
		t.Fatalf("executions = %d distinct keys = %d, want 2/2", count, distinct)
	}
}

// TestSideEffectDispatcherDiscardsUncommittedFacts proves a rolled-back
// transaction publishes nothing to either lane.
func TestSideEffectDispatcherDiscardsUncommittedFacts(t *testing.T) {
	tdb := testutils.CreateTestDB(t, true)
	t.Cleanup(func() { _ = tdb.Close() })
	data := tdb.SeedTestData(t)
	db := tdb.GetDatabase()

	repo := repository.NewActionRepository(db)
	actionID := createDurableTestAction(t, repo, data.WorkspaceID, "discarded", models.ActionTriggerItemCreated)

	actions := NewActionService(db, DefaultActionServiceConfig(), nil)
	t.Cleanup(actions.Stop)
	actions.InvalidateWorkspaceCache(data.WorkspaceID)
	assetActions := NewAssetActionService(db, DefaultActionServiceConfig(), nil)
	t.Cleanup(assetActions.Stop)

	dispatcher, err := NewSideEffectDispatcher(db, &NotificationService{}, actions, assetActions, DefaultSideEffectBudget())
	if err != nil {
		t.Fatalf("NewSideEffectDispatcher: %v", err)
	}
	dispatcher.Start(context.Background())
	t.Cleanup(func() { dispatcher.Shutdown(context.Background()) })

	fact := durableCreatedEvent(t, 42, "memory-created-42", data.WorkspaceID, 1, data.UserID)
	payload, err := json.Marshal(fact)
	if err != nil {
		t.Fatalf("marshal fact: %v", err)
	}
	effects := dispatcher.NewTransactionEffects()
	effects.(sideeffects.FactStager).StageFact(sideeffects.Candidate{
		EventType: itemevents.Created, Key: fact.Key, Payload: payload,
	})
	effects.Discard()

	drainDispatcher(t, dispatcher)
	if admitted := dispatcher.Stats().Admitted; admitted != 0 {
		t.Fatalf("discarded fact admitted %d times, want 0", admitted)
	}
	var executionCount int
	if err := db.QueryRow(`SELECT COUNT(*) FROM action_execution_logs WHERE durable_event_key = ? AND action_id = ?`, fact.Key, actionID).Scan(&executionCount); err != nil {
		t.Fatalf("count executions: %v", err)
	}
	if executionCount != 0 {
		t.Fatalf("discarded fact executed %d times, want 0", executionCount)
	}
}
