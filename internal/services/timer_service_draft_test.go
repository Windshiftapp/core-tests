//go:build test

package services

import (
	"errors"
	"testing"
	"time"

	"windshift/internal/testutils"
)

// draftMutation is a complete, valid worklog mutation used to book drafts.
func draftMutation(projectID int) WorklogMutationInput {
	return WorklogMutationInput{
		ProjectID:    projectID,
		Date:         "2026-07-14",
		Duration:     "1h",
		UserTimezone: "UTC",
	}
}

// rewindTimer moves an active timer's start into the past so a stop computes a
// deterministic elapsed duration without sleeping.
func rewindTimer(t *testing.T, env *timerTestEnv, timerID int, elapsed time.Duration) {
	t.Helper()
	if _, err := env.db.ExecWrite(`UPDATE active_timers SET start_time_utc = ? WHERE id = ?`, time.Now().UTC().Add(-elapsed).Unix(), timerID); err != nil {
		t.Fatalf("rewind timer: %v", err)
	}
}

func TestStopActiveTimer_ProjectlessTimerCreatesDraft(t *testing.T) {
	env := newTimerTestEnv(t)
	item := env.openItemID
	timer, err := env.svc.StartTimer(env.userID, env.openWSID, nil, &item, "work")
	if err != nil {
		t.Fatalf("StartTimer: %v", err)
	}

	result, err := env.svc.StopActiveTimer(env.userID, &timer.ID)
	if err != nil {
		t.Fatalf("StopActiveTimer: %v", err)
	}
	if result.Booked {
		t.Fatal("projectless timer booked a worklog")
	}
	if result.DraftID == nil {
		t.Fatal("projectless timer did not produce a draft")
	}

	var projectID *int
	var sourceTimerID *int
	if err := env.db.QueryRow(`SELECT project_id, source_timer_id FROM time_worklog_drafts WHERE id = ?`, *result.DraftID).Scan(&projectID, &sourceTimerID); err != nil {
		t.Fatalf("read draft: %v", err)
	}
	if projectID != nil {
		t.Errorf("draft project_id = %v, want NULL", *projectID)
	}
	if sourceTimerID == nil || *sourceTimerID != timer.ID {
		t.Errorf("draft source_timer_id = %v, want %d", sourceTimerID, timer.ID)
	}
	assertNoRows(t, env, "SELECT COUNT(*) FROM active_timers")
	assertNoRows(t, env, "SELECT COUNT(*) FROM time_worklogs")
}

func TestStopActiveTimer_MissingDescriptionCreatesDraft(t *testing.T) {
	env := newTimerTestEnv(t)
	projectID := env.projectID
	timer, err := env.svc.StartTimer(env.userID, env.openWSID, &projectID, nil, "")
	if err != nil {
		t.Fatalf("StartTimer: %v", err)
	}

	result, err := env.svc.StopActiveTimer(env.userID, &timer.ID)
	if err != nil {
		t.Fatalf("StopActiveTimer: %v", err)
	}
	if result.Booked || result.DraftID == nil {
		t.Fatalf("incomplete timer result = %+v, want draft", result)
	}
	var storedProjectID *int
	if err := env.db.QueryRow(`SELECT project_id FROM time_worklog_drafts WHERE id = ?`, *result.DraftID).Scan(&storedProjectID); err != nil {
		t.Fatalf("read draft: %v", err)
	}
	if storedProjectID == nil || *storedProjectID != env.projectID {
		t.Errorf("draft project_id = %v, want %d", storedProjectID, env.projectID)
	}
}

func TestStopActiveTimer_CompleteBooksWorklog(t *testing.T) {
	env := newTimerTestEnv(t)
	projectID := env.projectID
	timer, err := env.svc.StartTimer(env.userID, env.openWSID, &projectID, nil, "work")
	if err != nil {
		t.Fatalf("StartTimer: %v", err)
	}
	rewindTimer(t, env, timer.ID, 90*time.Second)

	result, err := env.svc.StopActiveTimer(env.userID, &timer.ID)
	if err != nil {
		t.Fatalf("StopActiveTimer: %v", err)
	}
	if !result.Booked || result.WorklogID == nil {
		t.Fatalf("complete timer result = %+v, want booked worklog", result)
	}
	assertRowCountIn(t, env, "SELECT COUNT(*) FROM time_worklogs", 1)
	assertNoRows(t, env, "SELECT COUNT(*) FROM time_worklog_drafts")
	assertNoRows(t, env, "SELECT COUNT(*) FROM active_timers")
}

func TestStopActiveTimer_SubMinuteTimerCreatesDraft(t *testing.T) {
	env := newTimerTestEnv(t)
	projectID := env.projectID
	timer, err := env.svc.StartTimer(env.userID, env.openWSID, &projectID, nil, "work")
	if err != nil {
		t.Fatalf("StartTimer: %v", err)
	}
	rewindTimer(t, env, timer.ID, 30*time.Second)

	result, err := env.svc.StopActiveTimer(env.userID, &timer.ID)
	if err != nil {
		t.Fatalf("StopActiveTimer: %v", err)
	}
	if result.Booked || result.DraftID == nil {
		t.Fatalf("sub-minute timer result = %+v, want a draft", result)
	}
	assertNoRows(t, env, "SELECT COUNT(*) FROM time_worklogs")
	// The project is retained so the completion modal can offer it.
	var storedProjectID *int
	if err := env.db.QueryRow(`SELECT project_id FROM time_worklog_drafts WHERE id = ?`, *result.DraftID).Scan(&storedProjectID); err != nil {
		t.Fatalf("read draft: %v", err)
	}
	if storedProjectID == nil || *storedProjectID != projectID {
		t.Errorf("draft project_id = %v, want %d", storedProjectID, projectID)
	}
}

func TestStopActiveTimer_OverLimitTimerCreatesDraft(t *testing.T) {
	env := newTimerTestEnv(t)
	projectID := env.projectID
	timer, err := env.svc.StartTimer(env.userID, env.openWSID, &projectID, nil, "work")
	if err != nil {
		t.Fatalf("StartTimer: %v", err)
	}
	rewindTimer(t, env, timer.ID, 25*time.Hour)

	result, err := env.svc.StopActiveTimer(env.userID, &timer.ID)
	if err != nil {
		t.Fatalf("StopActiveTimer: %v", err)
	}
	if result.Booked || result.DraftID == nil {
		t.Fatalf("over-limit timer result = %+v, want a draft", result)
	}
	assertNoRows(t, env, "SELECT COUNT(*) FROM time_worklogs")
}

func TestStopActiveTimer_RetryRecoversDraft(t *testing.T) {
	env := newTimerTestEnv(t)
	timer, err := env.svc.StartTimer(env.userID, env.openWSID, nil, nil, "work")
	if err != nil {
		t.Fatalf("StartTimer: %v", err)
	}
	first, err := env.svc.StopActiveTimer(env.userID, &timer.ID)
	if err != nil {
		t.Fatalf("first stop: %v", err)
	}
	if first.DraftID == nil {
		t.Fatal("first stop did not produce a draft")
	}

	retry, err := env.svc.StopActiveTimer(env.userID, &timer.ID)
	if err != nil {
		t.Fatalf("retry stop: %v", err)
	}
	if retry.DraftID == nil || *retry.DraftID != *first.DraftID {
		t.Fatalf("retry draft = %v, want %d", retry.DraftID, *first.DraftID)
	}
	assertRowCountIn(t, env, "SELECT COUNT(*) FROM time_worklog_drafts", 1)
}

func TestStopActiveTimer_RetryRecoversBookedWorklog(t *testing.T) {
	env := newTimerTestEnv(t)
	projectID := env.projectID
	timer, err := env.svc.StartTimer(env.userID, env.openWSID, &projectID, nil, "work")
	if err != nil {
		t.Fatalf("StartTimer: %v", err)
	}
	rewindTimer(t, env, timer.ID, 90*time.Second)
	first, err := env.svc.StopActiveTimer(env.userID, &timer.ID)
	if err != nil {
		t.Fatalf("first stop: %v", err)
	}
	if !first.Booked || first.WorklogID == nil {
		t.Fatalf("first stop = %+v, want booked", first)
	}

	retry, err := env.svc.StopActiveTimer(env.userID, &timer.ID)
	if err != nil {
		t.Fatalf("retry stop: %v", err)
	}
	if !retry.Booked || retry.WorklogID == nil || *retry.WorklogID != *first.WorklogID {
		t.Fatalf("retry = %+v, want booked worklog %d", retry, *first.WorklogID)
	}
	assertRowCountIn(t, env, "SELECT COUNT(*) FROM time_worklogs", 1)
}

func TestDraftOwnership_OtherUserCannotAccess(t *testing.T) {
	env := newTimerTestEnv(t)
	timer, err := env.svc.StartTimer(env.userID, env.openWSID, nil, nil, "work")
	if err != nil {
		t.Fatalf("StartTimer: %v", err)
	}
	result, err := env.svc.StopActiveTimer(env.userID, &timer.ID)
	if err != nil {
		t.Fatalf("StopActiveTimer: %v", err)
	}
	draftID := *result.DraftID

	if _, err := env.svc.GetDraft(env.otherUserID, draftID); !errors.Is(err, ErrTimerDraftNotFound) {
		t.Errorf("GetDraft as other user = %v, want ErrTimerDraftNotFound", err)
	}
	if _, err := env.svc.UpdateDraft(env.otherUserID, draftID, 1, draftMutation(0)); !errors.Is(err, ErrTimerDraftNotFound) {
		t.Errorf("UpdateDraft as other user = %v, want ErrTimerDraftNotFound", err)
	}
	if err := env.svc.DeleteDraft(env.otherUserID, draftID); !errors.Is(err, ErrTimerDraftNotFound) {
		t.Errorf("DeleteDraft as other user = %v, want ErrTimerDraftNotFound", err)
	}
	if _, err := env.svc.BookDraft(env.otherUserID, draftID, 1, "", draftMutation(env.projectID)); !errors.Is(err, ErrTimerDraftNotFound) {
		t.Errorf("BookDraft as other user = %v, want ErrTimerDraftNotFound", err)
	}
	// The owner's draft is untouched.
	if _, err := env.svc.GetDraft(env.userID, draftID); err != nil {
		t.Fatalf("owner GetDraft after foreign attempts: %v", err)
	}
}

func TestBookDraft_CreatesWorklogAndReplaysIdempotently(t *testing.T) {
	env := newTimerTestEnv(t)
	timer, err := env.svc.StartTimer(env.userID, env.openWSID, nil, nil, "work")
	if err != nil {
		t.Fatalf("StartTimer: %v", err)
	}
	result, err := env.svc.StopActiveTimer(env.userID, &timer.ID)
	if err != nil {
		t.Fatalf("StopActiveTimer: %v", err)
	}
	draft, err := env.svc.GetDraft(env.userID, *result.DraftID)
	if err != nil {
		t.Fatalf("GetDraft: %v", err)
	}

	worklog, err := env.svc.BookDraft(env.userID, draft.ID, draft.Version, "book-key-1", draftMutation(env.projectID))
	if err != nil {
		t.Fatalf("BookDraft: %v", err)
	}
	assertRowCountIn(t, env, "SELECT COUNT(*) FROM time_worklogs", 1)
	assertNoRows(t, env, "SELECT COUNT(*) FROM time_worklog_drafts")

	// Replaying the same key returns the same worklog even though the draft is
	// consumed.
	replay, err := env.svc.BookDraft(env.userID, draft.ID, draft.Version, "book-key-1", draftMutation(env.projectID))
	if err != nil {
		t.Fatalf("replay BookDraft: %v", err)
	}
	if replay.ID != worklog.ID {
		t.Fatalf("replay worklog id = %d, want %d", replay.ID, worklog.ID)
	}
	assertRowCountIn(t, env, "SELECT COUNT(*) FROM time_worklogs", 1)
}

func TestBookDraft_ConflictingKeyReuseConflicts(t *testing.T) {
	env := newTimerTestEnv(t)
	first := env.createDraft(t)
	second := env.createDraft(t)

	if _, err := env.svc.BookDraft(env.userID, first, 1, "shared-key", draftMutation(env.projectID)); err != nil {
		t.Fatalf("first BookDraft: %v", err)
	}
	if _, err := env.svc.BookDraft(env.userID, second, 1, "shared-key", draftMutation(env.projectID)); !errors.Is(err, ErrTimerDraftConflict) {
		t.Fatalf("conflicting BookDraft = %v, want ErrTimerDraftConflict", err)
	}
}

func TestUpdateDraft_StaleVersionConflicts(t *testing.T) {
	env := newTimerTestEnv(t)
	draftID := env.createDraft(t)

	if _, err := env.svc.UpdateDraft(env.userID, draftID, 1, draftMutation(env.projectID)); err != nil {
		t.Fatalf("UpdateDraft: %v", err)
	}
	if _, err := env.svc.UpdateDraft(env.userID, draftID, 1, draftMutation(env.projectID)); !errors.Is(err, ErrTimerDraftConflict) {
		t.Fatalf("stale UpdateDraft = %v, want ErrTimerDraftConflict", err)
	}
}

func TestDraftsInvisibleToWorklogReads(t *testing.T) {
	env := newTimerTestEnv(t)
	env.createDraft(t)
	assertNoRows(t, env, "SELECT COUNT(*) FROM time_worklogs")
}

func TestPrepareDraft_AllowsZeroLengthTimerInterval(t *testing.T) {
	env := newTimerTestEnv(t)
	// Start and stop persist whole Unix seconds, so a timer stopped within its
	// starting second legitimately has start_time == end_time and 0 minutes.
	start := time.Now().UTC().Unix()
	date := time.Unix(start, 0).UTC().Format("2006-01-02")

	if _, err := env.svc.worklogs.PrepareDraft(env.userID, WorklogMutationInput{
		PreserveStored:  true,
		Date:            date,
		StoredStartUnix: start,
		StoredEndUnix:   start,
		DurationMinutes: 0,
		UserTimezone:    "UTC",
	}); err != nil {
		t.Fatalf("PrepareDraft zero-length interval: %v", err)
	}

	// Finalized worklogs still reject a zero-length span.
	if _, err := env.svc.worklogs.Prepare(env.userID, WorklogMutationInput{
		ProjectID:       env.projectID,
		PreserveStored:  true,
		Date:            date,
		StoredStartUnix: start,
		StoredEndUnix:   start,
		DurationMinutes: 0,
		UserTimezone:    "UTC",
	}); err == nil {
		t.Fatal("Prepare accepted a zero-length finalized worklog interval")
	}
}

func TestBookDraft_RequiresProjectBookingPermission(t *testing.T) {
	env := newTimerTestEnv(t)
	// A project with explicit members excludes everyone else from booking.
	restricted := env.restrictedProject(t)

	timer, err := env.svc.StartTimer(env.userID, env.openWSID, nil, nil, "work")
	if err != nil {
		t.Fatalf("StartTimer: %v", err)
	}
	result, err := env.svc.StopActiveTimer(env.userID, &timer.ID)
	if err != nil {
		t.Fatalf("StopActiveTimer: %v", err)
	}
	draft, err := env.svc.GetDraft(env.userID, *result.DraftID)
	if err != nil {
		t.Fatalf("GetDraft: %v", err)
	}

	if _, err := env.svc.BookDraft(env.userID, draft.ID, draft.Version, "", draftMutation(restricted)); !errors.Is(err, ErrTimerForbidden) {
		t.Fatalf("BookDraft into restricted project = %v, want ErrTimerForbidden", err)
	}
	// The rejection must not book or consume the draft.
	assertNoRows(t, env, "SELECT COUNT(*) FROM time_worklogs")
	assertRowCountIn(t, env, "SELECT COUNT(*) FROM time_worklog_drafts", 1)
}

// restrictedProject creates a project with a member row for another user, which
// flips it into member-only booking for the test user.
func (e *timerTestEnv) restrictedProject(t *testing.T) int {
	t.Helper()
	id := testutils.InsertID(t, e.db, `INSERT INTO time_projects (customer_id, name, status) VALUES (?, 'Restricted', 'Active')`, e.customerID)
	projectID := int(id)
	if _, err := e.db.ExecWrite(`INSERT INTO time_project_members (project_id, member_type, member_id) VALUES (?, 'user', ?)`, projectID, e.otherUserID); err != nil {
		t.Fatalf("insert project member: %v", err)
	}
	return projectID
}

// createDraft starts and stops a projectless timer, returning the draft id.
func (e *timerTestEnv) createDraft(t *testing.T) int {
	t.Helper()
	timer, err := e.svc.StartTimer(e.userID, e.openWSID, nil, nil, "work")
	if err != nil {
		t.Fatalf("StartTimer: %v", err)
	}
	result, err := e.svc.StopActiveTimer(e.userID, &timer.ID)
	if err != nil {
		t.Fatalf("StopActiveTimer: %v", err)
	}
	if result.DraftID == nil {
		t.Fatal("stop did not produce a draft")
	}
	return *result.DraftID
}

func assertNoRows(t *testing.T, env *timerTestEnv, query string) {
	t.Helper()
	assertRowCountIn(t, env, query, 0)
}

func assertRowCountIn(t *testing.T, env *timerTestEnv, query string, want int) {
	t.Helper()
	var got int
	if err := env.db.QueryRow(query).Scan(&got); err != nil {
		t.Fatalf("count rows: %v", err)
	}
	if got != want {
		t.Fatalf("row count = %d, want %d (%s)", got, want, query)
	}
}
