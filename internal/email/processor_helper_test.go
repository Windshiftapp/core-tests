package email

import (
	"path/filepath"
	"testing"

	"windshift/internal/database"
	"windshift/internal/testutils"
)

// The external processor test overlay replaces core's package-local processor
// test file. Keep the shared integration helper available to package email.
func newProcessorTestDB(t *testing.T) database.Database {
	t.Helper()
	db, err := database.NewSQLiteDB(filepath.Join(t.TempDir(), "email-processor.db"))
	if err != nil {
		t.Fatalf("NewSQLiteDB: %v", err)
	}
	if err := db.Initialize(); err != nil {
		_ = db.Close()
		t.Fatalf("Initialize: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db
}

// SeedReplyKey exposes the shared reply-key fixture to the package's external
// tests (email_test), which cannot reach unexported test helpers.
func SeedReplyKey(t *testing.T, db database.Database, channelID, itemID int, recipient string) string {
	t.Helper()
	return testutils.SeedReplyKey(t, db, channelID, itemID, recipient)
}
