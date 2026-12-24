//go:build test

package repository

import (
	"context"
	"errors"
	"testing"

	"windshift/internal/testutils"
)

// MergedIntoItemID is called from the comment-create path with the request
// context; it must not outlive a cancelled request (WI-2088).
func TestItemRepository_MergedIntoItemIDHonorsContextCancellation(t *testing.T) {
	tdb := testutils.CreateTestDB(t, true)
	t.Cleanup(func() { tdb.Close() })

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	_, err := NewItemRepository(tdb.GetDatabase()).MergedIntoItemID(ctx, 1)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("MergedIntoItemID error = %v, want context.Canceled", err)
	}
}
