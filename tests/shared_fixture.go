package tests

import (
	"fmt"
	"sync"
	"testing"
)

// The shared fixture lets the bulk of the integration suite run against one
// long-lived server instead of booting a fresh server + database per test.
// Booting (migrations + ~15 schedulers + 22 rate limiters) and the auth
// bootstrap (setup/complete + login + token mint) dominated the suite runtime;
// most tests only need their own workspace, which they already create.
//
// Tests that need a pristine database or that mutate process-global state must
// call StartIsolatedTestServer instead of StartTestServer.
//
// This file is deliberately not a _test.go file: tests/stress imports
// "windshift/tests" as a library, so anything helpers.go references must be
// available outside the test build too.

var (
	sharedOnce sync.Once
	sharedInst *TestServer
	sharedStop func()
)

// sharedTestServer lazily boots the one server used by the whole package. The
// first caller wins; every later caller reuses the instance. It deliberately
// avoids *testing.T (no t.TempDir / t.Cleanup) so the fixture is not tied to
// the lifetime of whichever test happened to start it.
func sharedTestServer(t *testing.T, dbType string) *TestServer {
	t.Helper()
	sharedOnce.Do(func() {
		ts, stop, err := newTestServer(dbType, nil)
		if err != nil {
			panic(fmt.Sprintf("shared test server: %v", err))
		}
		ts.creds = &sharedCreds{}
		sharedInst, sharedStop = ts, stop
	})
	if sharedInst == nil {
		t.Fatal("shared test server was not created")
	}
	return sharedInst
}
