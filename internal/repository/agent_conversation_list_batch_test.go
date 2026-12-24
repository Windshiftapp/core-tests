//go:build test

package repository

import (
	"context"
	"fmt"
	"slices"
	"testing"
	"time"

	"windshift/internal/models"
	"windshift/internal/testutils"
)

func TestAgentConversationListForParticipantBatchesParticipants(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	fx := newConversationFixture(t)
	db := fx.repo.db
	base := time.Date(2026, 2, 1, 12, 0, 0, 0, time.UTC)

	const sessionCount = 405
	ids := make([]int, 0, sessionCount)
	for i := 0; i < sessionCount; i++ {
		var id int
		// Pairs share an updated_at to exercise the id DESC tiebreaker.
		updatedAt := base.Add(time.Duration(i/2) * time.Second)
		if err := db.QueryRowWrite(`
			INSERT INTO agent_sessions (session_type, owner_user_id, workspace_id, agent_profile_id, title, updated_at)
			VALUES ('standard', ?, 1, 73, ?, ?) RETURNING id
		`, fx.humanID, fmt.Sprintf("Session %03d", i), updatedAt).Scan(&id); err != nil {
			t.Fatalf("insert session %d: %v", i, err)
		}
		ids = append(ids, id)
		if _, err := db.Exec(`
			INSERT INTO agent_session_participants (session_id, user_id, participant_role)
			VALUES (?, ?, 'human'), (?, ?, 'agent')
		`, id, fx.humanID, id, fx.agentID); err != nil {
			t.Fatalf("insert participants %d: %v", i, err)
		}
		if i%17 == 0 {
			if _, err := db.Exec(`
				INSERT INTO agent_session_participants (session_id, user_id, participant_role)
				VALUES (?, ?, 'human')
			`, id, fx.otherID); err != nil {
				t.Fatalf("insert extra participant %d: %v", i, err)
			}
		}
	}

	counting := testutils.CountQueries(db)
	repo := NewAgentConversationRepository(counting)
	counting.ResetQueries()
	sessions, err := repo.ListForParticipant(ctx, fx.humanID, false)
	if err != nil {
		t.Fatalf("ListForParticipant: %v", err)
	}
	if len(sessions) != sessionCount {
		t.Fatalf("listed %d sessions, want %d", len(sessions), sessionCount)
	}
	wantOrder := make([]int, 0, sessionCount)
	for i := 0; i < sessionCount; i++ {
		wantOrder = append(wantOrder, ids[sessionCount-1-i])
	}
	gotOrder := make([]int, 0, sessionCount)
	for _, session := range sessions {
		gotOrder = append(gotOrder, session.ID)
	}
	if !slices.Equal(gotOrder, wantOrder) {
		t.Fatalf("session order mismatch: first got=%v want=%v", gotOrder[:5], wantOrder[:5])
	}
	if got := counting.CountQueriesContaining("FROM agent_session_participants p"); got != 2 {
		t.Fatalf("participant batches = %d, want 2 for %d sessions", got, sessionCount)
	}
	if got := counting.CountQueriesContaining("FROM agent_sessions WHERE id = ?"); got != 0 {
		t.Fatalf("ListForParticipant still issues %d point session reads", got)
	}

	for _, index := range []int{0, 1, sessionCount / 2, sessionCount - 1} {
		session := sessions[index]
		if session.ArchivedAt != nil || session.WorkspaceID == nil || *session.WorkspaceID != 1 || session.AgentProfileID == nil || *session.AgentProfileID != 73 {
			t.Fatalf("session fields = %+v", session)
		}
		if len(session.Participants) < 2 || session.Participants[0].ParticipantRole != "human" || session.Participants[0].UserID != fx.humanID {
			t.Fatalf("session %d participants = %+v", session.ID, session.Participants)
		}
		point, err := NewAgentConversationRepository(db).Get(ctx, session.ID)
		if err != nil {
			t.Fatalf("point read %d: %v", session.ID, err)
		}
		if !slices.EqualFunc(session.Participants, point.Participants, func(a, b models.AgentSessionParticipant) bool { return a == b }) {
			t.Fatalf("session %d participants = %+v, want %+v", session.ID, session.Participants, point.Participants)
		}
	}
}
