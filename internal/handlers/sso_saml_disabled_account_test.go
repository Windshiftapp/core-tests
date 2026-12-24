//go:build test

package handlers

import (
	"database/sql"
	"testing"
	"time"

	"windshift/internal/services"
	"windshift/internal/testutils"
)

// A refused SAML login must not repair verification state. FindOrCreateUser
// returns ErrAccountDisabled before the callback runs, so the "Account is
// disabled" response leaves email_verified, the verification token, and its
// expiry exactly as they were.
func TestSAMLDisabledLoginKeepsVerificationState(t *testing.T) {
	t.Parallel()
	tdb := testutils.CreateTestDB(t, true)
	defer tdb.Close()

	expires := time.Now().Add(24 * time.Hour).UTC().Truncate(time.Second)
	var userID int
	if err := tdb.QueryRowWrite(`
		INSERT INTO users (
			email, username, first_name, last_name, is_active, email_verified,
			password_hash, email_verification_token, email_verification_expires
		) VALUES ('disabled-saml@example.com', 'disabled-saml', 'Disabled', 'User', false, false, NULL, 'verification-token', ?)
		RETURNING id
	`, expires).Scan(&userID); err != nil {
		t.Fatalf("Create disabled user: %v", err)
	}

	f := newSAMLLoginFixture(t, tdb)
	f.handler.emailVerificationService = services.NewEmailVerificationService(tdb.Database, nil, "http://localhost")
	req := f.login(t, "disabled-saml@example.com")
	f.callback(t, signedSAMLForm(t, req), "Account is disabled")

	var verified bool
	var token sql.NullString
	var tokenExpires sql.NullTime
	if err := tdb.QueryRow(`
		SELECT email_verified, email_verification_token, email_verification_expires
		FROM users WHERE id = ?
	`, userID).Scan(&verified, &token, &tokenExpires); err != nil {
		t.Fatalf("Load verification state: %v", err)
	}
	if verified {
		t.Error("Expected the refused login to leave email_verified false")
	}
	if !token.Valid || token.String != "verification-token" {
		t.Errorf("Verification token = %v, want the untouched token", token)
	}
	if !tokenExpires.Valid || !tokenExpires.Time.Equal(expires) {
		t.Errorf("Verification expiry = %v, want %v", tokenExpires, expires)
	}

	var links int
	if err := tdb.QueryRow(`SELECT COUNT(*) FROM user_external_accounts WHERE user_id = ?`, userID).Scan(&links); err != nil {
		t.Fatalf("Count external accounts: %v", err)
	}
	if links != 0 {
		t.Errorf("Expected no external account link, got %d", links)
	}
}
