//go:build test

package services

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"windshift/internal/database"
	"windshift/internal/models"
	"windshift/internal/testutils"
)

// capturingEffects records the SLA occurrences the emitter stages into a
// transaction without publishing them to a live lane.
type capturingEffects struct {
	occurrences []SLAOccurrence
}

func (c *capturingEffects) Publish() {}
func (c *capturingEffects) Discard() {}
func (c *capturingEffects) StageSLAOccurrence(occurrence SLAOccurrence) {
	c.occurrences = append(c.occurrences, occurrence)
}

type slaSideEffectFixture struct {
	db          database.Database
	emitter     *SLASideEffectEmitter
	captured    *capturingEffects
	workspaceID int
	itemID      int
	metricID    int
}

func newSLASideEffectFixture(t *testing.T) *slaSideEffectFixture {
	t.Helper()
	tdb := testutils.CreateTestDB(t, true)
	t.Cleanup(func() { _ = tdb.Close() })
	db := tdb.GetDatabase()

	var workspaceID int
	if err := db.QueryRowWrite(`INSERT INTO workspaces (name, key) VALUES ('SLA FX', 'SLAFX') RETURNING id`).Scan(&workspaceID); err != nil {
		t.Fatalf("insert workspace: %v", err)
	}
	var itemID int
	if err := db.QueryRowWrite(`INSERT INTO items (workspace_id, workspace_item_number, title, frac_index) VALUES (?, 7, 'Overdue ticket', ?) RETURNING id`,
		workspaceID, testutils.NextTestFracIndex()).Scan(&itemID); err != nil {
		t.Fatalf("insert item: %v", err)
	}
	var metricID int
	if err := db.QueryRowWrite(`INSERT INTO sla_metrics (workspace_id, name, is_active) VALUES (?, 'First response', true) RETURNING id`, workspaceID).Scan(&metricID); err != nil {
		t.Fatalf("insert metric: %v", err)
	}

	fixture := &slaSideEffectFixture{
		db: db, emitter: NewSLASideEffectEmitter(),
		workspaceID: workspaceID, itemID: itemID, metricID: metricID,
	}
	database.SetTxEffectsFactory(func() database.TxEffects {
		fixture.captured = &capturingEffects{}
		return fixture.captured
	})
	t.Cleanup(func() { database.SetTxEffectsFactory(nil) })
	return fixture
}

func (f *slaSideEffectFixture) cycle(breachedAt time.Time) *models.ItemSLACycle {
	return &models.ItemSLACycle{
		ID: 42, ItemID: f.itemID, MetricID: f.metricID, CycleNo: 1,
		Status: models.SLACycleOngoing, GoalDurationMs: 3_600_000, ElapsedMs: 4_000_000,
		BreachedAt: &breachedAt,
	}
}

func (f *slaSideEffectFixture) emitBreach(t *testing.T, cycle *models.ItemSLACycle, deadline time.Time) {
	t.Helper()
	if err := database.WithTx(f.db, func(tx database.Tx) error {
		return f.emitter.EmitBreach(context.Background(), tx, cycle, f.workspaceID, deadline)
	}); err != nil {
		t.Fatalf("EmitBreach: %v", err)
	}
}

func TestSLASideEffectEmitterStagesBreachOccurrence(t *testing.T) {
	fixture := newSLASideEffectFixture(t)
	deadline := time.Date(2025, 1, 8, 13, 0, 0, 0, time.UTC)

	fixture.emitBreach(t, fixture.cycle(deadline), deadline)

	if len(fixture.captured.occurrences) != 1 {
		t.Fatalf("staged occurrences = %d, want 1", len(fixture.captured.occurrences))
	}
	occurrence := fixture.captured.occurrences[0]
	if occurrence.EventType != models.EventSLABreached || occurrence.Trigger != string(models.ActionTriggerSLABreached) {
		t.Fatalf("occurrence = %#v", occurrence)
	}
	if occurrence.ItemID != fixture.itemID || occurrence.MetricID != fixture.metricID || occurrence.CycleID != 42 {
		t.Fatalf("occurrence identity = %#v", occurrence)
	}
	if occurrence.WorkspaceID != fixture.workspaceID {
		t.Fatalf("occurrence workspace = %d, want %d", occurrence.WorkspaceID, fixture.workspaceID)
	}
	if !occurrence.FiredAt.Equal(deadline) {
		t.Fatalf("fired_at = %s, want the deadline %s", occurrence.FiredAt, deadline)
	}
	if occurrence.BreachedAt == nil || !occurrence.BreachedAt.Equal(deadline) {
		t.Fatalf("breached_at = %v, want %s", occurrence.BreachedAt, deadline)
	}
}

func TestSLASideEffectEmitterStagesWarningThreshold(t *testing.T) {
	fixture := newSLASideEffectFixture(t)
	deadline := time.Date(2025, 1, 8, 12, 45, 0, 0, time.UTC)

	if err := database.WithTx(fixture.db, func(tx database.Tx) error {
		return fixture.emitter.EmitWarning(context.Background(), tx, fixture.cycle(time.Now().UTC()), fixture.workspaceID, "75pct", deadline)
	}); err != nil {
		t.Fatalf("EmitWarning: %v", err)
	}
	if len(fixture.captured.occurrences) != 1 {
		t.Fatalf("staged occurrences = %d, want 1", len(fixture.captured.occurrences))
	}
	occurrence := fixture.captured.occurrences[0]
	if occurrence.EventType != models.EventSLAWarning || occurrence.Trigger != string(models.ActionTriggerSLAWarning) {
		t.Fatalf("occurrence = %#v", occurrence)
	}
	if occurrence.ThresholdKey != "75pct" {
		t.Fatalf("threshold = %q, want 75pct", occurrence.ThresholdKey)
	}
}

// TestSLASideEffectEmitterSuppressesImportOrigin asserts an imported SLA cycle
// never reaches a lane, so an import cannot drive live output.
func TestSLASideEffectEmitterSuppressesImportOrigin(t *testing.T) {
	fixture := newSLASideEffectFixture(t)
	deadline := time.Date(2025, 1, 8, 13, 0, 0, 0, time.UTC)
	cycle := fixture.cycle(deadline)
	cycle.Origin = models.SLAOriginImport

	fixture.emitBreach(t, cycle, deadline)

	if len(fixture.captured.occurrences) != 0 {
		t.Fatalf("imported SLA staged %d occurrences, want 0", len(fixture.captured.occurrences))
	}
}

// TestBuildSLAActionEventEnrichesOccurrence proves enrichment happens in the
// worker, after the SLA job committed.
func TestBuildSLAActionEventEnrichesOccurrence(t *testing.T) {
	fixture := newSLASideEffectFixture(t)
	occurrence := SLAOccurrence{
		EventType: models.EventSLAWarning, Trigger: string(models.ActionTriggerSLAWarning),
		WorkspaceID: fixture.workspaceID,
		CycleID:     42, ItemID: fixture.itemID, MetricID: fixture.metricID,
		ThresholdKey: "75pct", ElapsedMs: 4_000_000, GoalDurationMs: 3_600_000,
	}

	event, err := buildSLAActionEvent(context.Background(), fixture.db, occurrence)
	if err != nil {
		t.Fatalf("buildSLAActionEvent: %v", err)
	}
	if event == nil {
		t.Fatal("buildSLAActionEvent returned nil")
	}
	if event.WorkspaceID != fixture.workspaceID || event.ItemID != fixture.itemID {
		t.Fatalf("event identity = %#v", event)
	}
	if event.NewValues["metric_id"] != fixture.metricID || event.NewValues["cycle_id"] != int64(42) {
		t.Fatalf("event values = %#v", event.NewValues)
	}
	if event.NewValues["item_key"] != "SLAFX-7" || event.NewValues["metric_name"] != "First response" {
		t.Fatalf("event enrichment = %#v", event.NewValues)
	}
	if event.NewValues["threshold_key"] != "75pct" {
		t.Fatalf("threshold_key = %v", event.NewValues["threshold_key"])
	}
}

// TestBuildSLANotificationEventEnrichesOccurrence mirrors the action test for
// the notification lane.
func TestBuildSLANotificationEventEnrichesOccurrence(t *testing.T) {
	fixture := newSLASideEffectFixture(t)
	deadline := time.Date(2025, 1, 8, 13, 0, 0, 0, time.UTC)
	occurrence := SLAOccurrence{
		EventType: models.EventSLABreached, Trigger: string(models.ActionTriggerSLABreached),
		WorkspaceID: fixture.workspaceID,
		CycleID:     42, ItemID: fixture.itemID, MetricID: fixture.metricID,
		BreachedAt: &deadline, ElapsedMs: 4_000_000, GoalDurationMs: 3_600_000,
	}

	event, err := buildSLANotificationEvent(context.Background(), fixture.db, occurrence)
	if err != nil {
		t.Fatalf("buildSLANotificationEvent: %v", err)
	}
	if event == nil {
		t.Fatal("buildSLANotificationEvent returned nil")
	}
	if event.EventType != models.EventSLABreached || event.ItemID != fixture.itemID {
		t.Fatalf("event = %#v", event)
	}
	if event.TemplateData["item.key"] != "SLAFX-7" {
		t.Fatalf("item.key = %v, want SLAFX-7", event.TemplateData["item.key"])
	}
}

// TestSLAEnrichmentDropsMovedItem asserts an effect is dropped when the item
// moved after the lifecycle fact committed, so the old workspace's breach does
// not route into the destination's rules.
func TestSLAEnrichmentDropsMovedItem(t *testing.T) {
	fixture := newSLASideEffectFixture(t)
	var destinationID int
	if err := fixture.db.QueryRowWrite(`INSERT INTO workspaces (name, key) VALUES ('Destination', 'DEST') RETURNING id`).Scan(&destinationID); err != nil {
		t.Fatalf("insert destination workspace: %v", err)
	}
	if _, err := fixture.db.Exec(`UPDATE items SET workspace_id = ? WHERE id = ?`, destinationID, fixture.itemID); err != nil {
		t.Fatalf("move item: %v", err)
	}

	occurrence := SLAOccurrence{
		EventType: models.EventSLABreached, Trigger: string(models.ActionTriggerSLABreached),
		WorkspaceID: fixture.workspaceID,
		CycleID:     42, ItemID: fixture.itemID, MetricID: fixture.metricID,
		ElapsedMs: 4_000_000, GoalDurationMs: 3_600_000,
	}
	actionEvent, err := buildSLAActionEvent(context.Background(), fixture.db, occurrence)
	if err != nil {
		t.Fatalf("buildSLAActionEvent: %v", err)
	}
	if actionEvent != nil {
		t.Fatalf("moved item produced action event %#v, want none", actionEvent)
	}
	notificationEvent, err := buildSLANotificationEvent(context.Background(), fixture.db, occurrence)
	if err != nil {
		t.Fatalf("buildSLANotificationEvent: %v", err)
	}
	if notificationEvent != nil {
		t.Fatalf("moved item produced notification event %#v, want none", notificationEvent)
	}
}

// TestStableSLAOccurrenceKeyDistinguishesOccurrences proves two warnings on one
// item get distinct idempotency keys, and two breaches on one re-goaled cycle
// are distinct by firing deadline.
func TestStableSLAOccurrenceKeyDistinguishesOccurrences(t *testing.T) {
	deadline := time.Date(2025, 1, 8, 13, 0, 0, 0, time.UTC)
	base := SLAOccurrence{
		Trigger: string(models.ActionTriggerSLAWarning), WorkspaceID: 1,
		ItemID: 7, MetricID: 3, CycleID: 42, ThresholdKey: "50pct", FiredAt: deadline,
	}

	other := base
	other.ThresholdKey = "75pct"
	if stableSLAOccurrenceKey(base) == stableSLAOccurrenceKey(other) {
		t.Fatal("distinct thresholds produced the same occurrence key")
	}

	other = base
	other.FiredAt = deadline.Add(time.Hour)
	if stableSLAOccurrenceKey(base) == stableSLAOccurrenceKey(other) {
		t.Fatal("distinct firing deadlines produced the same occurrence key")
	}

	if stableSLAOccurrenceKey(base) != stableSLAOccurrenceKey(base) {
		t.Fatal("a duplicate observation of one deadline produced different keys")
	}
}

// dedupNotificationManager mimics the production manager's delivery-key
// idempotency: a repeated delivery key does not create a second inbox row.
type dedupNotificationManager struct {
	mu   sync.Mutex
	rows []models.Notification
	seen map[string]struct{}
}

func newDedupNotificationManager() *dedupNotificationManager {
	return &dedupNotificationManager{seen: make(map[string]struct{})}
}

func (m *dedupNotificationManager) AddNotification(notification models.Notification) (models.Notification, error) {
	_, err := m.AddNotificationsContext(context.Background(), []models.Notification{notification})
	return notification, err
}

func (m *dedupNotificationManager) AddNotifications(notifications []models.Notification) ([]models.Notification, error) {
	return m.AddNotificationsContext(context.Background(), notifications)
}

func (m *dedupNotificationManager) AddNotificationsContext(_ context.Context, notifications []models.Notification) ([]models.Notification, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, notification := range notifications {
		if notification.DeliveryKey != "" {
			if _, exists := m.seen[notification.DeliveryKey]; exists {
				continue
			}
			m.seen[notification.DeliveryKey] = struct{}{}
		}
		m.rows = append(m.rows, notification)
	}
	return notifications, nil
}

func (m *dedupNotificationManager) DeleteUserNotifications(int) error       { return nil }
func (m *dedupNotificationManager) MarkNotificationsSent([]int) error       { return nil }
func (m *dedupNotificationManager) MarkNotificationsSendFailed([]int) error { return nil }
func (m *dedupNotificationManager) RollbackNotificationsSent([]int) error   { return nil }

func (m *dedupNotificationManager) count() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.rows)
}

// TestSLAOccurrenceNotificationDeliveryKeyDeduplicates proves the notification
// lane passes the occurrence key through, so a duplicate admission of one
// deadline creates one inbox row while a re-armed deadline creates another.
func TestSLAOccurrenceNotificationDeliveryKeyDeduplicates(t *testing.T) {
	db := createTestDB(t)
	defer func() { _ = db.Close() }()
	env := seedFullNotificationEnv(t, db)

	settingID := insertNotificationSetting(t, db, env.actorUserID)
	if _, err := db.Exec(`INSERT INTO configuration_set_notification_settings (configuration_set_id, notification_setting_id, created_at) VALUES (?, ?, CURRENT_TIMESTAMP)`, env.configSetID, settingID); err != nil {
		t.Fatalf("link notification setting: %v", err)
	}
	if _, err := db.Exec(`
		INSERT INTO notification_event_rules (
			notification_setting_id, event_type, is_enabled,
			notify_assignee, notify_creator, notify_watchers, notify_workspace_admins,
			custom_recipients, message_template, created_at, updated_at
		) VALUES (?, ?, TRUE, FALSE, FALSE, FALSE, TRUE, NULL, NULL, CURRENT_TIMESTAMP, CURRENT_TIMESTAMP)
	`, settingID, models.EventSLABreached); err != nil {
		t.Fatalf("insert SLA rule: %v", err)
	}

	metricID := testutils.InsertID(t, db, `INSERT INTO sla_metrics (workspace_id, name, is_active) VALUES (?, 'Resolution', true)`, env.workspaceID)

	manager := newDedupNotificationManager()
	service := NewNotificationService(db, manager, nil, NotificationServiceConfig{RefreshInterval: time.Hour, EventBufferSize: 100})
	defer func() { _ = service.Close() }()

	deadline := time.Date(2025, 1, 8, 13, 0, 0, 0, time.UTC)
	occurrence := SLAOccurrence{
		EventType: models.EventSLABreached, Trigger: string(models.ActionTriggerSLABreached),
		WorkspaceID: env.workspaceID, CycleID: 42, ItemID: env.itemID, MetricID: metricID,
		FiredAt: deadline, ElapsedMs: 4_000_000, GoalDurationMs: 3_600_000,
	}
	if err := service.processSLAOccurrence(context.Background(), occurrence, "sla-deadline-1"); err != nil {
		t.Fatalf("first admission: %v", err)
	}
	if err := service.processSLAOccurrence(context.Background(), occurrence, "sla-deadline-1"); err != nil {
		t.Fatalf("duplicate admission: %v", err)
	}
	if got := manager.count(); got != 1 {
		t.Fatalf("inbox rows after duplicate admission = %d, want 1", got)
	}

	rearmed := occurrence
	rearmed.FiredAt = deadline.Add(2 * time.Hour)
	if err := service.processSLAOccurrence(context.Background(), rearmed, "sla-deadline-2"); err != nil {
		t.Fatalf("re-armed admission: %v", err)
	}
	if got := manager.count(); got != 2 {
		t.Fatalf("inbox rows after re-armed deadline = %d, want 2", got)
	}
}

func TestSLANotificationAuditDeliversToAssigneeAndCreator(t *testing.T) {
	t.Parallel()
	for _, eventType := range []string{models.EventSLAWarning, models.EventSLABreached} {
		for _, assignee := range []bool{true, false} {
			t.Run(fmt.Sprintf("%s/assignee=%t", eventType, assignee), func(t *testing.T) {
				db := createTestDB(t)
				defer func() { _ = db.Close() }()
				env := seedFullNotificationEnv(t, db)
				settingID := insertNotificationSetting(t, db, env.actorUserID)
				if _, err := db.Exec(`INSERT INTO configuration_set_notification_settings (configuration_set_id, notification_setting_id) VALUES (?, ?)`, env.configSetID, settingID); err != nil {
					t.Fatal(err)
				}
				if _, err := db.Exec(`INSERT INTO notification_event_rules
					(notification_setting_id, event_type, is_enabled, notify_assignee, notify_creator, message_template)
					VALUES (?, ?, true, ?, ?, '{event.type}: {item.key} ({workspace.name}) by {user.name}')`,
					settingID, eventType, assignee, !assignee); err != nil {
					t.Fatal(err)
				}
				metric := testutils.InsertID(t, db, `INSERT INTO sla_metrics (workspace_id, name, is_active) VALUES (?, 'Resolution', true)`, env.workspaceID)
				manager := newDedupNotificationManager()
				service := NewNotificationService(db, manager, nil, DefaultNotificationServiceConfig())
				defer func() { _ = service.Close() }()
				occurrence := SLAOccurrence{EventType: eventType, WorkspaceID: env.workspaceID, ItemID: env.itemID, MetricID: metric}
				if err := service.processSLAOccurrence(context.Background(), occurrence, "test-occurrence"); err != nil {
					t.Fatal(err)
				}
				wantID := env.creatorID
				if assignee {
					wantID = env.assigneeID
				}
				if len(manager.rows) != 1 || manager.rows[0].UserID != wantID || !strings.HasSuffix(manager.rows[0].Message, " by System") {
					t.Fatalf("delivery = %+v, want one rendered SLA notification to %d", manager.rows, wantID)
				}
			})
		}
	}
}
