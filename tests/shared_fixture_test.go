package tests

import (
	"os"
	"testing"
)

// TestMain owns the lifetime of the shared server so it outlives any single
// test's cleanup. The fixture itself lives in shared_fixture.go.
func TestMain(m *testing.M) {
	code := m.Run()
	if sharedStop != nil {
		sharedStop()
	}
	os.Exit(code)
}
