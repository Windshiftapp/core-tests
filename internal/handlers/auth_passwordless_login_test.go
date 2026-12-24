//go:build test

package handlers

import (
	"net/http"
	"testing"

	"golang.org/x/crypto/bcrypt"

	"windshift/internal/testutils"
)

// Users without a password (admin-created without one, invited but not yet
// activated, SCIM-provisioned) store NULL in password_hash. Password login for
// such an account must be the same generic 401 as a wrong password, not a 500
// from scanning NULL into models.User.PasswordHash.
func TestPasswordLoginRejectsUserWithoutPassword(t *testing.T) {
	tdb := testutils.CreateTestDB(t, true)
	defer tdb.Close()

	hash, err := bcrypt.GenerateFromPassword([]byte("correct horse battery staple"), bcrypt.DefaultCost)
	if err != nil {
		t.Fatalf("GenerateFromPassword: %v", err)
	}
	insertAuthTestUser(t, tdb.DB, "has-password@example.com", "has-password", string(hash))
	if _, err := tdb.Exec(`
		INSERT INTO users (email, username, first_name, last_name, password_hash, is_active, email_verified, created_at, updated_at)
		VALUES ('no-password@example.com', 'no-password', 'No', 'Password', NULL, true, true, CURRENT_TIMESTAMP, CURRENT_TIMESTAMP)
	`); err != nil {
		t.Fatalf("insert passwordless user: %v", err)
	}

	handler := newPasswordAuthHandler(t, tdb.DB)

	// Baseline: a wrong password for an account that has one.
	wrongPassword, _ := performPasswordLoginFrom(t, handler, "has-password", "wrong password", "198.51.100.60:1234")
	if wrongPassword.Code != http.StatusUnauthorized {
		t.Fatalf("wrong-password status = %d, want 401; body=%s", wrongPassword.Code, wrongPassword.Body.String())
	}

	passwordless, cookies := performPasswordLoginFrom(t, handler, "no-password@example.com", "anything", "198.51.100.61:1234")
	if passwordless.Code != http.StatusUnauthorized {
		t.Fatalf("passwordless login status = %d, want 401; body=%s", passwordless.Code, passwordless.Body.String())
	}
	if len(cookies) != 0 {
		t.Errorf("expected no session cookies, got %d", len(cookies))
	}
	if passwordless.Body.String() != wrongPassword.Body.String() {
		t.Errorf("passwordless response = %s, want the same generic body as a wrong password: %s",
			passwordless.Body.String(), wrongPassword.Body.String())
	}
}
