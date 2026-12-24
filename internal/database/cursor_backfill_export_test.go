//go:build test

package database

// BackfillIntakesForConnectionTest exposes the historical migration to its
// external-package tests without changing the production API.
func BackfillIntakesForConnectionTest(db Database) error {
	return backfillIntakesFromChannels(db)
}
