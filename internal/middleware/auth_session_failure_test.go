package middleware

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"windshift/internal/auth"
)

func TestSessionFailureClearsCookieOnlyOnDefinitiveRejection(t *testing.T) {
	cases := []struct {
		name        string
		err         error
		wantMessage string
		wantClear   bool
	}{
		{"not found", auth.ErrSessionNotFound, "Session not found", true},
		{"expired", auth.ErrSessionExpired, "Session expired", true},
		{"invalid", auth.ErrInvalidSession, "Invalid session", true},
		{"wrapped expired", fmt.Errorf("load session: %w", auth.ErrSessionExpired), "Session expired", true},
		{"cancelled request", context.Canceled, "Authentication failed", false},
		{"database failure", errors.New("database is locked"), "Authentication failed", false},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			message, clear := sessionFailure(testCase.err)
			if message != testCase.wantMessage {
				t.Errorf("message = %q, want %q", message, testCase.wantMessage)
			}
			if clear != testCase.wantClear {
				t.Errorf("clearCookie = %v, want %v", clear, testCase.wantClear)
			}
		})
	}
}
