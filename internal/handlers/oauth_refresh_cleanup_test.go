//go:build test

package handlers

import (
	"testing"
	"time"
)

// A restart must not invalidate refresh tokens: cleanup only removes expired
// access-token rows, and an OAuth refresh row cascades on api_token_id.
func TestCleanupExpiredTokensPreservesLiveRefreshToken(t *testing.T) {
	h, tm, db, initial := newOAuthRefreshRotationTest(t)

	// Simulate the access token (1h TTL) ageing out while the refresh token
	// (30d TTL) is untouched.
	if _, err := db.ExecWrite(
		`UPDATE api_tokens SET expires_at = ? WHERE expires_at IS NOT NULL`,
		time.Now().Add(-time.Minute),
	); err != nil {
		t.Fatalf("expire access token: %v", err)
	}

	cleaned, err := tm.CleanupExpiredTokens()
	if err != nil {
		t.Fatalf("cleanup expired tokens: %v", err)
	}
	if cleaned != 0 {
		t.Fatalf("cleanup deleted %d access rows still backing a live refresh token", cleaned)
	}
	if n := countRows(t, db, `SELECT COUNT(*) FROM oauth_refresh_tokens`); n != 1 {
		t.Fatalf("refresh-token rows after cleanup = %d, want 1", n)
	}

	rr := redeemRefresh(h, initial.RefreshToken)
	if rr.Code != 200 {
		t.Fatalf("refresh after cleanup status = %d, want 200; body=%s", rr.Code, rr.Body.String())
	}
}

// Keeping the access-token row for an unexpired refresh token also keeps the
// rotation lineage: replaying a rotated token must still revoke the family.
func TestCleanupExpiredTokensPreservesRotationReplayDetection(t *testing.T) {
	h, tm, db, initial := newOAuthRefreshRotationTest(t)

	rr := redeemRefresh(h, initial.RefreshToken)
	if rr.Code != 200 {
		t.Fatalf("initial refresh status = %d, want 200; body=%s", rr.Code, rr.Body.String())
	}
	replacement := decodeOAuthTokenResponse(t, rr)

	// Rotation expired the old access token and revoked the old refresh row,
	// but the old access row has to survive as its lineage anchor.
	cleaned, err := tm.CleanupExpiredTokens()
	if err != nil {
		t.Fatalf("cleanup expired tokens: %v", err)
	}
	if cleaned != 0 {
		t.Fatalf("cleanup deleted %d access rows still anchoring rotation lineage", cleaned)
	}

	replay := redeemRefresh(h, initial.RefreshToken)
	if replay.Code != 400 {
		t.Fatalf("replayed refresh status = %d, want 400; body=%s", replay.Code, replay.Body.String())
	}
	if n := countRows(t, db, `SELECT COUNT(*) FROM oauth_refresh_tokens WHERE revoked_at IS NULL`); n != 0 {
		t.Fatalf("active refresh tokens after replayed rotation = %d, want 0", n)
	}
	if _, _, err := tm.ValidateToken(replacement.AccessToken); err == nil {
		t.Fatal("access token from replayed refresh family remained valid")
	}
}

// Once the refresh token itself expires, the pair is dead weight and the next
// cleanup removes the access row and, via the cascade, the refresh row.
func TestCleanupExpiredTokensRemovesExpiredRefreshFamily(t *testing.T) {
	_, tm, db, _ := newOAuthRefreshRotationTest(t)

	past := time.Now().Add(-time.Minute)
	if _, err := db.ExecWrite(`UPDATE api_tokens SET expires_at = ?`, past); err != nil {
		t.Fatalf("expire access token: %v", err)
	}
	if _, err := db.ExecWrite(`UPDATE oauth_refresh_tokens SET expires_at = ?`, past); err != nil {
		t.Fatalf("expire refresh token: %v", err)
	}

	if _, err := tm.CleanupExpiredTokens(); err != nil {
		t.Fatalf("cleanup expired tokens: %v", err)
	}
	if n := countRows(t, db, `SELECT COUNT(*) FROM oauth_refresh_tokens`); n != 0 {
		t.Fatalf("expired refresh-token rows after cleanup = %d, want 0", n)
	}
	if n := countRows(t, db, `SELECT COUNT(*) FROM api_tokens`); n != 0 {
		t.Fatalf("expired access-token rows after cleanup = %d, want 0", n)
	}
}
