//go:build test

package services

import (
	"context"
	"testing"
	"time"

	"windshift/internal/auth"
	"windshift/internal/testutils"
)

func TestActionScriptCredentialRevocationInvalidatesWarmCache(t *testing.T) {
	tdb := testutils.CreateTestDB(t, true)
	data := tdb.SeedTestData(t)
	tokens := auth.NewTokenManager(tdb.GetDatabase(), nil)
	before := time.Now()
	credential, err := MintActionScriptCredential(context.Background(), tokens, data.UserID)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = RevokeActionScriptCredential(tokens, credential, data.UserID) })
	if credential.ExpiresAt.Before(before.Add(ActionScriptTokenTTL)) || credential.ExpiresAt.After(time.Now().Add(ActionScriptTokenTTL)) {
		t.Fatalf("expiry: %v", credential.ExpiresAt)
	}
	user, token, err := tokens.ValidateToken(credential.Token)
	if err != nil {
		t.Fatal(err)
	}
	if user.ID != data.UserID || !token.IsTemporary {
		t.Fatalf("wrong credential identity: %#v %#v", user, token)
	}
	if err := RevokeActionScriptCredential(tokens, credential, data.UserID); err != nil {
		t.Fatal(err)
	}
	if _, _, err := tokens.ValidateToken(credential.Token); err == nil {
		t.Fatal("warm cache accepted revoked script credential")
	}
}
