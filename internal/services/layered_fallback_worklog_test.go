package services

import (
	"testing"
	"time"

	"windshift/internal/repository"
	"windshift/internal/testutils"
)

// TestCreateDetailRollsBackWhenJoinedReadFails guards the layered-fallback
// audit finding that a failed post-insert detail read left a committed worklog
// behind, so a caller retry could double-book time.
func TestCreateDetailRollsBackWhenJoinedReadFails(t *testing.T) {
	tdb := testutils.CreateTestDB(t, true)
	if tdb.Engine == "sqlite" {
		t.Cleanup(func() { _ = tdb.Close() })
	}
	db := tdb.DB

	userID := testutils.InsertID(t, db,
		`INSERT INTO users (username, email, first_name, last_name, password_hash) VALUES ('worklog-user', 'worklog@example.com', 'Work', 'Log', 'x')`)
	// A project without a customer organisation cannot satisfy the joined
	// display query, so CreateDetail must roll the insert back.
	projectID := testutils.InsertID(t, db, `INSERT INTO time_projects (name) VALUES ('No customer project')`)

	repo := repository.NewTimeWorklogRepository(db)
	now := time.Now().Unix()
	_, err := repo.CreateDetail(repository.NewWorklog{
		ProjectID:       projectID,
		UserID:          userID,
		Description:     "unbookable read",
		DateUnix:        now,
		StartTimeUnix:   now,
		EndTimeUnix:     now + 1800,
		DurationMinutes: 30,
	})
	if err == nil {
		t.Fatal("expected the joined detail read to fail for a project without a customer")
	}

	var rows int
	if err := db.QueryRow(`SELECT COUNT(*) FROM time_worklogs WHERE project_id = ?`, projectID).Scan(&rows); err != nil {
		t.Fatalf("count worklogs: %v", err)
	}
	if rows != 0 {
		t.Fatalf("worklog rows = %d, want 0 (the insert must roll back with the failed read)", rows)
	}
}

// TestBookDraftConflictingKeyDoesNotReplayAnotherDraft guards the audit
// finding that a reused idempotency key returned another draft's worklog as a
// successful replay while the caller's own draft still existed.
func TestBookDraftConflictingKeyDoesNotReplayAnotherDraft(t *testing.T) {
	tdb := testutils.CreateTestDB(t, true)
	if tdb.Engine == "sqlite" {
		t.Cleanup(func() { _ = tdb.Close() })
	}
	db := tdb.DB

	userID := testutils.InsertID(t, db,
		`INSERT INTO users (username, email, first_name, last_name, password_hash) VALUES ('draft-user', 'draft@example.com', 'Draft', 'User', 'x')`)
	projectID := testutils.InsertID(t, db, `INSERT INTO time_projects (name) VALUES ('Draft project')`)
	now := time.Now().Unix()
	draftA := testutils.InsertID(t, db,
		`INSERT INTO time_worklog_drafts (user_id, description, created_at, updated_at, version) VALUES (?, 'A', ?, ?, 1)`,
		userID, now, now)
	draftB := testutils.InsertID(t, db,
		`INSERT INTO time_worklog_drafts (user_id, description, created_at, updated_at, version) VALUES (?, 'B', ?, ?, 1)`,
		userID, now, now)

	repo := repository.NewTimeWorklogDraftRepository(db)
	input := func(description string) repository.CreateWorklogInput {
		return repository.CreateWorklogInput{
			ProjectID:       projectID,
			UserID:          userID,
			Description:     description,
			DateUnix:        int(now),
			StartTimeUnix:   int(now),
			EndTimeUnix:     int(now + 1800),
			DurationMinutes: 30,
			NowUnix:         now,
		}
	}

	first, err := repo.BookDraft(draftA, userID, 1, input("A"), "shared-key")
	if err != nil {
		t.Fatalf("BookDraft A: %v", err)
	}
	if first.DraftID == nil || *first.DraftID != draftA {
		t.Fatalf("first booking draft = %v, want %d", first.DraftID, draftA)
	}

	second, err := repo.BookDraft(draftB, userID, 1, input("B"), "shared-key")
	if err != nil {
		t.Fatalf("BookDraft B: %v", err)
	}
	if second.DraftID == nil || *second.DraftID != draftA {
		t.Fatalf("conflicting booking draft = %v, want the original draft %d", second.DraftID, draftA)
	}

	var remaining int
	if err := db.QueryRow(`SELECT COUNT(*) FROM time_worklog_drafts WHERE id = ?`, draftB).Scan(&remaining); err != nil {
		t.Fatalf("count B: %v", err)
	}
	if remaining != 1 {
		t.Fatalf("B draft rows = %d, want 1 (a conflicting key must not consume it)", remaining)
	}

	// The conflicting call must not persist a second worklog: one row, 30
	// minutes, not two rows totaling 60.
	var worklogs, minutes int
	if err := db.QueryRow(
		`SELECT COUNT(*), COALESCE(SUM(duration_minutes), 0) FROM time_worklogs WHERE project_id = ?`,
		projectID,
	).Scan(&worklogs, &minutes); err != nil {
		t.Fatalf("read persisted worklogs: %v", err)
	}
	if worklogs != 1 || minutes != 30 {
		t.Fatalf("persisted worklogs = %d rows / %d minutes, want 1 row / 30 minutes", worklogs, minutes)
	}
}
