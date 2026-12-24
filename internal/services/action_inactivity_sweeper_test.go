//go:build test

package services

import (
	"encoding/json"
	"strconv"
	"testing"
	"time"

	"windshift/internal/database"
	"windshift/internal/models"
	"windshift/internal/testutils"
)

type inactivityFixture struct {
	db          database.Database
	sweeper     *ActionInactivitySweeper
	emitter     *stubNodeAPI
	workspaceID int
	openStatus  int
	doneStatus  int
	itemNumber  int
	statusSeq   int
}

func newInactivityFixture(t *testing.T) *inactivityFixture {
	t.Helper()
	tdb := testutils.CreateTestDB(t, true)
	t.Cleanup(func() { _ = tdb.Close() })
	db := tdb.GetDatabase()

	var workspaceID int
	if err := db.QueryRowWrite(`INSERT INTO workspaces (name, key) VALUES ('Inactive WS', 'INACT') RETURNING id`).Scan(&workspaceID); err != nil {
		t.Fatalf("insert workspace: %v", err)
	}

	f := &inactivityFixture{db: db, workspaceID: workspaceID, emitter: &stubNodeAPI{}}
	f.sweeper = NewActionInactivitySweeper(db, f.emitter, ActionInactivitySweeperConfig{TickInterval: time.Hour, BatchSize: 100})
	f.openStatus = f.mustInsertStatus(t, "Open", false)
	f.doneStatus = f.mustInsertStatus(t, "Done", true)
	return f
}

func (f *inactivityFixture) mustInsertStatus(t *testing.T, name string, completed bool) int {
	t.Helper()
	var categoryID int
	if err := f.db.QueryRowWrite(`INSERT INTO status_categories (name, color, is_completed) VALUES (?, '#123456', ?) RETURNING id`, name+" category", completed).Scan(&categoryID); err != nil {
		t.Fatalf("insert status category %s: %v", name, err)
	}
	f.statusSeq++
	statusName := name + "-" + strconv.Itoa(f.statusSeq) // status names are globally unique
	var id int
	if err := f.db.QueryRowWrite(`INSERT INTO statuses (name, category_id) VALUES (?, ?) RETURNING id`, statusName, categoryID).Scan(&id); err != nil {
		t.Fatalf("insert status %s: %v", statusName, err)
	}
	return id
}

// insertItem returns an open item last updated at updatedAt.
func (f *inactivityFixture) insertItem(t *testing.T, title string, statusID, itemTypeID int, updatedAt time.Time) int {
	t.Helper()
	f.itemNumber++
	var id int
	var err error
	if itemTypeID > 0 {
		err = f.db.QueryRowWrite(`INSERT INTO items (workspace_id, workspace_item_number, title, description, status_id, item_type_id, frac_index, updated_at) VALUES (?, ?, ?, 'x', ?, ?, ?, ?) RETURNING id`,
			f.workspaceID, f.itemNumber, title, statusID, itemTypeID, testutils.NextTestFracIndex(), updatedAt).Scan(&id)
	} else {
		err = f.db.QueryRowWrite(`INSERT INTO items (workspace_id, workspace_item_number, title, description, status_id, frac_index, updated_at) VALUES (?, ?, ?, 'x', ?, ?, ?) RETURNING id`,
			f.workspaceID, f.itemNumber, title, statusID, testutils.NextTestFracIndex(), updatedAt).Scan(&id)
	}
	if err != nil {
		t.Fatalf("insert item %s: %v", title, err)
	}
	return id
}

func (f *inactivityFixture) insertComment(t *testing.T, itemID int, at time.Time) {
	t.Helper()
	if _, err := f.db.Exec(`INSERT INTO comments (item_id, author_id, content, is_private, created_at, updated_at) VALUES (?, ?, 'note', false, ?, ?)`,
		itemID, 1, at, at); err != nil {
		t.Fatalf("insert comment: %v", err)
	}
}

func (f *inactivityFixture) insertInactiveAction(t *testing.T, hours int) *models.Action {
	t.Helper()
	config, err := json.Marshal(models.ActionTriggerConfig{InactiveHours: hours})
	if err != nil {
		t.Fatalf("marshal config: %v", err)
	}
	var id int
	createdAt := time.Now().UTC()
	if err := f.db.QueryRowWrite(`INSERT INTO actions (workspace_id, name, is_enabled, trigger_type, trigger_config, created_at, updated_at) VALUES (?, 'stale sweep', true, 'item_inactive', ?, ?, ?) RETURNING id`,
		f.workspaceID, string(config), createdAt, createdAt).Scan(&id); err != nil {
		t.Fatalf("insert action: %v", err)
	}
	actions, err := f.sweeper.actions.ListEnabledByTrigger(models.ActionTriggerItemInactive)
	if err != nil || len(actions) == 0 {
		t.Fatalf("load action: %v (len %d)", err, len(actions))
	}
	return actions[len(actions)-1]
}

func (f *inactivityFixture) markItemMerged(t *testing.T, itemID, intoID int) {
	t.Helper()
	if _, err := f.db.Exec(`UPDATE items SET merged_into_item_id = ? WHERE id = ?`, intoID, itemID); err != nil {
		t.Fatalf("merge item: %v", err)
	}
}

func TestInactivitySweeperFiresOnlyForStaleOpenItems(t *testing.T) {
	f := newInactivityFixture(t)
	now := time.Now().UTC()
	action := f.insertInactiveAction(t, 24)

	stale := f.insertItem(t, "stale", f.openStatus, 0, now.Add(-48*time.Hour))
	fresh := f.insertItem(t, "fresh", f.openStatus, 0, now.Add(-1*time.Hour))
	completed := f.insertItem(t, "completed", f.doneStatus, 0, now.Add(-72*time.Hour))
	f.markItemMerged(t, f.insertItem(t, "merged away", f.openStatus, 0, now.Add(-72*time.Hour)), stale)

	emitted := f.sweeper.SweepOnce(now)
	if emitted != 1 {
		t.Fatalf("emitted = %d, want exactly the stale open item", emitted)
	}
	event := f.emitter.emitted[0]
	if event.ItemID != stale || event.WorkspaceID != f.workspaceID {
		t.Fatalf("event = item %d ws %d, want item %d ws %d", event.ItemID, event.WorkspaceID, stale, f.workspaceID)
	}
	if event.EventType != models.ActionTriggerItemInactive {
		t.Fatalf("event type = %s", event.EventType)
	}
	if event.NewValues["action_id"] != action.ID {
		t.Fatalf("event not targeted at action %d: %v", action.ID, event.NewValues)
	}
	_ = fresh
	_ = completed
}

func TestInactivitySweeperCommentActivityKeepsItemEligible(t *testing.T) {
	f := newInactivityFixture(t)
	now := time.Now().UTC()
	f.insertInactiveAction(t, 24)

	item := f.insertItem(t, "old update, fresh comment", f.openStatus, 0, now.Add(-72*time.Hour))
	f.insertComment(t, item, now.Add(-1*time.Hour))

	if emitted := f.sweeper.SweepOnce(now); emitted != 0 {
		t.Fatalf("emitted = %d, want 0: the fresh comment makes the item active", emitted)
	}
}

func TestInactivitySweeperDoesNotRefireWithoutNewActivity(t *testing.T) {
	f := newInactivityFixture(t)
	now := time.Now().UTC()
	f.insertInactiveAction(t, 24)
	item := f.insertItem(t, "stale", f.openStatus, 0, now.Add(-48*time.Hour))

	if emitted := f.sweeper.SweepOnce(now); emitted != 1 {
		t.Fatalf("first sweep emitted %d, want 1", emitted)
	}
	if emitted := f.sweeper.SweepOnce(now.Add(time.Hour)); emitted != 0 {
		t.Fatalf("second sweep emitted %d, want 0: same stale period must not re-fire", emitted)
	}

	// New activity re-arms the trigger; after the threshold passes again the
	// item fires once more.
	newerActivity := now.Add(2 * time.Hour)
	f.insertComment(t, item, newerActivity)
	if emitted := f.sweeper.SweepOnce(newerActivity.Add(time.Hour)); emitted != 0 {
		t.Fatalf("emitted %d within the fresh threshold window, want 0", emitted)
	}
	if emitted := f.sweeper.SweepOnce(newerActivity.Add(25 * time.Hour)); emitted != 1 {
		t.Fatalf("re-armed sweep emitted %d, want 1", emitted)
	}
}

func TestInactivitySweeperSkipsZeroThresholdActions(t *testing.T) {
	f := newInactivityFixture(t)
	now := time.Now().UTC()

	config, err := json.Marshal(models.ActionTriggerConfig{})
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	if _, err := f.db.Exec(`INSERT INTO actions (workspace_id, name, is_enabled, trigger_type, trigger_config, created_at, updated_at) VALUES (?, 'misconfigured', true, 'item_inactive', ?, ?, ?)`,
		f.workspaceID, string(config), now, now); err != nil {
		t.Fatalf("insert action: %v", err)
	}
	f.insertItem(t, "very stale", f.openStatus, 0, now.Add(-720*time.Hour))

	if emitted := f.sweeper.SweepOnce(now); emitted != 0 {
		t.Fatalf("emitted = %d, want 0 for an action without a threshold", emitted)
	}
}

func TestInactivitySweeperOnlyFiresItsOwnAction(t *testing.T) {
	f := newInactivityFixture(t)
	now := time.Now().UTC()
	first := f.insertInactiveAction(t, 24)
	second := f.insertInactiveAction(t, 24)

	if first.ID == second.ID {
		t.Fatal("fixture produced one action, want two")
	}
	f.insertItem(t, "stale", f.openStatus, 0, now.Add(-48*time.Hour))

	if emitted := f.sweeper.SweepOnce(now); emitted != 2 {
		t.Fatalf("emitted = %d, want one event per configured action", emitted)
	}
	if len(f.emitter.emitted) != 2 {
		t.Fatalf("emitter saw %d events, want 2", len(f.emitter.emitted))
	}
	sawFirst, sawSecond := false, false
	for _, event := range f.emitter.emitted {
		switch event.NewValues["action_id"] {
		case first.ID:
			sawFirst = true
		case second.ID:
			sawSecond = true
		}
	}
	if !sawFirst || !sawSecond {
		t.Fatalf("events not targeted per action: %v", f.emitter.emitted)
	}
}

// A secondary item_inactive trigger (one that is not the action's primary
// trigger) must still schedule its own threshold and identify itself in the
// emitted event.
func TestInactivitySweeperFiresSecondaryTrigger(t *testing.T) {
	f := newInactivityFixture(t)
	now := time.Now().UTC()
	config, err := json.Marshal(models.ActionTriggerConfig{InactiveHours: 24})
	if err != nil {
		t.Fatalf("marshal config: %v", err)
	}
	createdAt := now.Add(-time.Hour)
	var actionID int
	if err := f.db.QueryRowWrite(`INSERT INTO actions (workspace_id, name, is_enabled, trigger_type, trigger_config, created_at, updated_at) VALUES (?, 'secondary inactive', true, 'item_created', '{}', ?, ?) RETURNING id`,
		f.workspaceID, createdAt, createdAt).Scan(&actionID); err != nil {
		t.Fatalf("insert action: %v", err)
	}
	if _, err := f.db.ExecWrite(`INSERT INTO action_triggers (action_id, position, trigger_type, trigger_config) VALUES (?, 1, 'item_inactive', ?)`,
		actionID, string(config)); err != nil {
		t.Fatalf("insert secondary trigger: %v", err)
	}

	item := f.insertItem(t, "stale secondary", f.openStatus, 0, now.Add(-48*time.Hour))
	if emitted := f.sweeper.SweepOnce(now); emitted != 1 {
		t.Fatalf("emitted = %d, want the stale item to fire the secondary trigger", emitted)
	}
	event := f.emitter.emitted[0]
	if event.ItemID != item {
		t.Fatalf("event item = %d, want %d", event.ItemID, item)
	}
	if event.NewValues["action_id"] != actionID {
		t.Fatalf("event action = %v, want %d", event.NewValues["action_id"], actionID)
	}
	if event.NewValues["trigger_position"] != 1 {
		t.Fatalf("event trigger_position = %v, want 1", event.NewValues["trigger_position"])
	}
}

// Two item_inactive triggers on one action keep independent marks: the shorter
// threshold firing must not suppress the longer one for the same idle period.
func TestInactivitySweeperFiresEachThresholdIndependently(t *testing.T) {
	f := newInactivityFixture(t)
	now := time.Now().UTC()
	shortCfg, err := json.Marshal(models.ActionTriggerConfig{InactiveHours: 24})
	if err != nil {
		t.Fatalf("marshal short config: %v", err)
	}
	longCfg, err := json.Marshal(models.ActionTriggerConfig{InactiveHours: 48})
	if err != nil {
		t.Fatalf("marshal long config: %v", err)
	}
	createdAt := now.Add(-time.Hour)
	var actionID int
	if err := f.db.QueryRowWrite(`INSERT INTO actions (workspace_id, name, is_enabled, trigger_type, trigger_config, created_at, updated_at) VALUES (?, 'two thresholds', true, 'item_inactive', ?, ?, ?) RETURNING id`,
		f.workspaceID, string(shortCfg), createdAt, createdAt).Scan(&actionID); err != nil {
		t.Fatalf("insert action: %v", err)
	}
	if _, err := f.db.ExecWrite(`INSERT INTO action_triggers (action_id, position, trigger_type, trigger_config) VALUES (?, 0, 'item_inactive', ?), (?, 1, 'item_inactive', ?)`,
		actionID, string(shortCfg), actionID, string(longCfg)); err != nil {
		t.Fatalf("insert triggers: %v", err)
	}
	item := f.insertItem(t, "stale for both", f.openStatus, 0, now.Add(-72*time.Hour))

	// At 25 hours idle only the 24-hour trigger qualifies.
	if emitted := f.sweeper.SweepOnce(now.Add(-47 * time.Hour)); emitted != 1 {
		t.Fatalf("short-threshold sweep emitted %d, want 1", emitted)
	}
	if pos := f.emitter.emitted[0].NewValues["trigger_position"]; pos != 0 {
		t.Fatalf("short-threshold position = %v, want 0", pos)
	}
	// At 49 hours the 48-hour trigger still fires despite the earlier mark.
	if emitted := f.sweeper.SweepOnce(now.Add(-23 * time.Hour)); emitted != 1 {
		t.Fatalf("long-threshold sweep emitted %d, want 1", emitted)
	}
	event := f.emitter.emitted[1]
	if event.ItemID != item {
		t.Fatalf("long-threshold item = %d, want %d", event.ItemID, item)
	}
	if pos := event.NewValues["trigger_position"]; pos != 1 {
		t.Fatalf("long-threshold position = %v, want 1", pos)
	}
}

// Removing an earlier trigger renumbers the remaining triggers. The firing
// mark must follow the trigger identity, not its position, so the same idle
// period does not fire again after the reorder.
func TestInactivitySweeperMarkSurvivesTriggerRemoval(t *testing.T) {
	f := newInactivityFixture(t)
	now := time.Now().UTC()
	config, err := json.Marshal(models.ActionTriggerConfig{InactiveHours: 24})
	if err != nil {
		t.Fatalf("marshal config: %v", err)
	}
	createdAt := now.Add(-time.Hour)
	var actionID int
	if err := f.db.QueryRowWrite(`INSERT INTO actions (workspace_id, name, is_enabled, trigger_type, trigger_config, created_at, updated_at) VALUES (?, 'reorder', true, 'manual', '{}', ?, ?) RETURNING id`,
		f.workspaceID, createdAt, createdAt).Scan(&actionID); err != nil {
		t.Fatalf("insert action: %v", err)
	}
	if _, err := f.db.ExecWrite(`INSERT INTO action_triggers (action_id, position, trigger_type, trigger_config) VALUES (?, 0, 'manual', '{}'), (?, 1, 'item_inactive', ?)`,
		actionID, actionID, string(config)); err != nil {
		t.Fatalf("insert triggers: %v", err)
	}
	item := f.insertItem(t, "stale", f.openStatus, 0, now.Add(-48*time.Hour))

	if emitted := f.sweeper.SweepOnce(now); emitted != 1 {
		t.Fatalf("first sweep emitted %d, want 1", emitted)
	}
	if pos := f.emitter.emitted[0].NewValues["trigger_position"]; pos != 1 {
		t.Fatalf("first sweep position = %v, want 1", pos)
	}

	// Drop the manual trigger; the item_inactive trigger moves to position 0.
	if _, err := f.db.ExecWrite(`DELETE FROM action_triggers WHERE action_id = ? AND trigger_type = 'manual'`, actionID); err != nil {
		t.Fatalf("delete manual trigger: %v", err)
	}
	if _, err := f.db.ExecWrite(`UPDATE action_triggers SET position = 0 WHERE action_id = ? AND trigger_type = 'item_inactive'`, actionID); err != nil {
		t.Fatalf("renumber trigger: %v", err)
	}

	if emitted := f.sweeper.SweepOnce(now); emitted != 0 {
		t.Fatalf("sweep after reorder emitted %d, want 0 for the same idle period", emitted)
	}
	_ = item
}

// A pre-upgrade mark is backfilled with the action's trigger_config by the
// mark-key migration, so it must still suppress a re-fire for the same idle
// period.
func TestInactivitySweeperPreservesMigratedMark(t *testing.T) {
	f := newInactivityFixture(t)
	now := time.Now().UTC()
	action := f.insertInactiveAction(t, 24)
	item := f.insertItem(t, "stale with migrated mark", f.openStatus, 0, now.Add(-48*time.Hour))
	if _, err := f.db.ExecWrite(`INSERT INTO action_trigger_marks (action_id, item_id, trigger_key, last_activity_at, marked_at) VALUES (?, ?, ?, ?, ?)`,
		action.ID, item, models.ActionTriggerKey(models.ActionTriggerItemInactive, action.TriggerConfig), now.Add(-48*time.Hour), now); err != nil {
		t.Fatalf("insert migrated mark: %v", err)
	}
	if emitted := f.sweeper.SweepOnce(now); emitted != 0 {
		t.Fatalf("emitted = %d, want 0: the migrated mark must suppress re-firing", emitted)
	}
}

// A migrated 24-hour mark must not suppress a newly added 48-hour trigger on
// the same action.
func TestInactivitySweeperMigratedMarkDoesNotBlockNewThreshold(t *testing.T) {
	f := newInactivityFixture(t)
	now := time.Now().UTC()
	shortCfg, err := json.Marshal(models.ActionTriggerConfig{InactiveHours: 24})
	if err != nil {
		t.Fatalf("marshal short config: %v", err)
	}
	longCfg, err := json.Marshal(models.ActionTriggerConfig{InactiveHours: 48})
	if err != nil {
		t.Fatalf("marshal long config: %v", err)
	}
	createdAt := now.Add(-time.Hour)
	var actionID int
	if err := f.db.QueryRowWrite(`INSERT INTO actions (workspace_id, name, is_enabled, trigger_type, trigger_config, created_at, updated_at) VALUES (?, 'upgraded thresholds', true, 'item_inactive', ?, ?, ?) RETURNING id`,
		f.workspaceID, string(shortCfg), createdAt, createdAt).Scan(&actionID); err != nil {
		t.Fatalf("insert action: %v", err)
	}
	if _, err := f.db.ExecWrite(`INSERT INTO action_triggers (action_id, position, trigger_type, trigger_config) VALUES (?, 0, 'item_inactive', ?), (?, 1, 'item_inactive', ?)`,
		actionID, string(shortCfg), actionID, string(longCfg)); err != nil {
		t.Fatalf("insert triggers: %v", err)
	}
	item := f.insertItem(t, "stale for both", f.openStatus, 0, now.Add(-72*time.Hour))
	// The migrated mark carries the 24-hour trigger's config.
	if _, err := f.db.ExecWrite(`INSERT INTO action_trigger_marks (action_id, item_id, trigger_key, last_activity_at, marked_at) VALUES (?, ?, ?, ?, ?)`,
		actionID, item, models.ActionTriggerKey(models.ActionTriggerItemInactive, string(shortCfg)), now.Add(-72*time.Hour), now); err != nil {
		t.Fatalf("insert migrated mark: %v", err)
	}

	if emitted := f.sweeper.SweepOnce(now); emitted != 1 {
		t.Fatalf("emitted = %d, want the 48-hour trigger to fire", emitted)
	}
	if pos := f.emitter.emitted[0].NewValues["trigger_position"]; pos != 1 {
		t.Fatalf("fired position = %v, want 1", pos)
	}
}

// An empty-key mark is not a wildcard: it belongs to no trigger, so it must
// not suppress a trigger whose key differs. (The migration backfills legacy
// marks, so empty keys should not survive an upgrade.)
func TestInactivitySweeperIgnoresEmptyKeyMark(t *testing.T) {
	f := newInactivityFixture(t)
	now := time.Now().UTC()
	action := f.insertInactiveAction(t, 24)
	item := f.insertItem(t, "stale with empty-key mark", f.openStatus, 0, now.Add(-48*time.Hour))
	if _, err := f.db.ExecWrite(`INSERT INTO action_trigger_marks (action_id, item_id, trigger_key, last_activity_at, marked_at) VALUES (?, ?, '', ?, ?)`,
		action.ID, item, now.Add(-48*time.Hour), now); err != nil {
		t.Fatalf("insert empty-key mark: %v", err)
	}
	if emitted := f.sweeper.SweepOnce(now); emitted != 1 {
		t.Fatalf("emitted = %d, want 1: an empty-key mark is not the trigger's key", emitted)
	}
}

// Saving an action re-serializes its trigger config (the editor parses and
// re-encodes it). That write must not re-arm the inactivity mark; only a real
// threshold change may fire again.
func TestInactivitySweeperMarkSurvivesConfigReserialization(t *testing.T) {
	f := newInactivityFixture(t)
	now := time.Now().UTC()
	spaced := `{"inactive_hours": 24}`
	compact := `{"inactive_hours":24}`
	createdAt := now.Add(-time.Hour)
	var actionID int
	if err := f.db.QueryRowWrite(`INSERT INTO actions (workspace_id, name, is_enabled, trigger_type, trigger_config, created_at, updated_at) VALUES (?, 'reserialized', true, 'item_inactive', ?, ?, ?) RETURNING id`,
		f.workspaceID, spaced, createdAt, createdAt).Scan(&actionID); err != nil {
		t.Fatalf("insert action: %v", err)
	}
	if _, err := f.db.ExecWrite(`INSERT INTO action_triggers (action_id, position, trigger_type, trigger_config) VALUES (?, 0, 'item_inactive', ?)`,
		actionID, spaced); err != nil {
		t.Fatalf("insert trigger: %v", err)
	}
	item := f.insertItem(t, "stale", f.openStatus, 0, now.Add(-72*time.Hour))
	if _, err := f.db.ExecWrite(`INSERT INTO action_trigger_marks (action_id, item_id, trigger_key, last_activity_at, marked_at) VALUES (?, ?, ?, ?, ?)`,
		actionID, item, models.ActionTriggerKey(models.ActionTriggerItemInactive, spaced), now.Add(-72*time.Hour), now); err != nil {
		t.Fatalf("insert mark: %v", err)
	}
	if emitted := f.sweeper.SweepOnce(now); emitted != 0 {
		t.Fatalf("first sweep emitted %d, want 0", emitted)
	}

	// The editor's re-serialization must not change the trigger identity.
	if _, err := f.db.ExecWrite(`UPDATE action_triggers SET trigger_config = ? WHERE action_id = ?`, compact, actionID); err != nil {
		t.Fatalf("reserialize trigger: %v", err)
	}
	if _, err := f.db.ExecWrite(`UPDATE actions SET trigger_config = ? WHERE id = ?`, compact, actionID); err != nil {
		t.Fatalf("reserialize action: %v", err)
	}
	if emitted := f.sweeper.SweepOnce(now); emitted != 0 {
		t.Fatalf("sweep after reserialization emitted %d, want 0", emitted)
	}

	// A genuine threshold change is a new trigger and may fire.
	if _, err := f.db.ExecWrite(`UPDATE action_triggers SET trigger_config = ? WHERE action_id = ?`, `{"inactive_hours":48}`, actionID); err != nil {
		t.Fatalf("change threshold: %v", err)
	}
	if _, err := f.db.ExecWrite(`UPDATE actions SET trigger_config = ? WHERE id = ?`, `{"inactive_hours":48}`, actionID); err != nil {
		t.Fatalf("change action threshold: %v", err)
	}
	if emitted := f.sweeper.SweepOnce(now); emitted != 1 {
		t.Fatalf("sweep after threshold change emitted %d, want 1", emitted)
	}
}
