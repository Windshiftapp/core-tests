//go:build test

package auth

import (
	"errors"
	"strconv"
	"testing"
	"time"

	"windshift/internal/testutils"
)

func TestPasskeyCompletionLifetimeAndDenials(t *testing.T) {
	for _, pendingType := range []string{AuthPendingEnrollment, AuthPendingPasskeyVerification} {
		for _, remember := range []bool{false, true} {
			t.Run(pendingType+"/remember="+strconv.FormatBool(remember), func(t *testing.T) {
				db := testutils.CreateTestDB(t, true)
				t.Cleanup(func() { _ = db.Close() })
				userID := testutils.InsertID(t, db, `INSERT INTO users (email, username, first_name, last_name, is_active) VALUES (?, ?, 'Test', 'User', true)`, "pending@example.test", "pending")
				manager := NewSessionManagerWithValidationCacheTTL(db, false, false, nil, "test-secret", "strict", time.Minute)
				t.Cleanup(func() { _ = manager.Close() })
				session, err := manager.CreateSession(userID, sessionValidationTestIP, "test", remember)
				if err != nil {
					t.Fatal(err)
				}
				if err := manager.SetAuthPending(session.ID, pendingType); err != nil {
					t.Fatal(err)
				}
				for range 2 {
					pending, err := manager.ValidateSession(session.Token, sessionValidationTestIP)
					if err != nil || pending.AuthPendingType != pendingType {
						t.Fatalf("pending session = %+v, error %v; want type %s through cache", pending, err, pendingType)
					}
				}
				before := time.Now()
				if err := manager.ClearEnrollmentRequired(session.ID); err != nil {
					t.Fatal(err)
				}
				after := time.Now()
				validated, err := manager.ValidateSession(session.Token, sessionValidationTestIP)
				if err != nil {
					t.Fatal(err)
				}
				duration := DefaultSessionDuration
				if remember {
					duration = ExtendedSessionDuration
				}
				if validated.EnrollmentRequired || validated.AuthPendingType != "" || validated.ExpiresAt.Before(before.Add(duration)) || validated.ExpiresAt.After(after.Add(duration)) {
					t.Fatalf("completed session = %+v, expected full session with duration %v", validated, duration)
				}
				if err := manager.ClearEnrollmentRequired(session.ID); !errors.Is(err, ErrInvalidSession) {
					t.Fatalf("repeat completion error = %v, want ErrInvalidSession", err)
				}
			})
		}
	}
	for _, state := range []string{"expired", "revoked"} {
		t.Run(state, func(t *testing.T) {
			db, manager, session := newSessionValidationTestManager(t, 0)
			if err := manager.SetAuthPending(session.ID, AuthPendingEnrollment); err != nil {
				t.Fatal(err)
			}
			if state == "expired" {
				if _, err := db.ExecWrite(`UPDATE user_sessions SET expires_at = ? WHERE id = ?`, time.Now().Add(-time.Hour), session.ID); err != nil {
					t.Fatal(err)
				}
			} else if err := manager.DeleteSession(session.Token); err != nil {
				t.Fatal(err)
			}
			if err := manager.ClearEnrollmentRequired(session.ID); !errors.Is(err, ErrInvalidSession) {
				t.Fatalf("completion error = %v, want ErrInvalidSession", err)
			}
			var required bool
			if err := db.QueryRow(`SELECT enrollment_required FROM user_sessions WHERE id = ?`, session.ID).Scan(&required); err != nil {
				t.Fatal(err)
			}
			if !required {
				t.Fatal("denied completion cleared the restriction")
			}
		})
	}
}
