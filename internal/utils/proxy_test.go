//go:build test

package utils

import (
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"strings"
	"testing"
)

// Go caches the proxy environment process-wide on the first
// http.ProxyFromEnvironment call, so mutating env vars in-process cannot
// reliably exercise the helper. Each scenario therefore re-invokes this test
// binary with a fully controlled proxy environment.
const (
	proxyScenarioEnv = "WINDSHIFT_PROXY_TEST_SCENARIO"
	proxyAllowEnv    = "WINDSHIFT_PROXY_TEST_ALLOW_LOCAL"
	proxyWantEnv     = "WINDSHIFT_PROXY_TEST_WANT"
	proxyOKMarker    = "WINDSHIFT_PROXY_SCENARIO_OK"
)

// TestProxyFromEnvironmentUnlessBlocked pins the policy gate behind the
// SSRF-safe transports' Proxy hook: HTTP(S)_PROXY must be honored while local
// connections are allowed (the default) and ignored after
// --allow-local-connections=false. A leaked proxy in blocked mode would let the
// proxy dial the real destination, bypassing the post-resolution SSRF
// blocklist, so the fail-closed direction is the invariant.
func TestProxyFromEnvironmentUnlessBlocked(t *testing.T) {
	if scenario := os.Getenv(proxyScenarioEnv); scenario != "" {
		runProxyScenario(t, scenario, os.Getenv(proxyAllowEnv) == "1", os.Getenv(proxyWantEnv))
		return
	}

	scenarios := []struct {
		name            string
		allowLocal      bool
		httpsProxy      string
		httpsProxyLower string
		noProxy         string
		want            string // proxy host the helper must return; "" means nil
	}{
		{
			name:       "proxy honored when local connections allowed",
			allowLocal: true,
			httpsProxy: "http://proxy.example:3128",
			want:       "proxy.example:3128",
		},
		{
			name:            "lowercase proxy env honored when local connections allowed",
			allowLocal:      true,
			httpsProxyLower: "http://proxy.example:3128",
			want:            "proxy.example:3128",
		},
		{
			name:       "NO_PROXY suppresses the proxy",
			allowLocal: true,
			httpsProxy: "http://proxy.example:3128",
			noProxy:    "*",
			want:       "",
		},
		{
			name:       "proxy ignored when local connections blocked",
			allowLocal: false,
			httpsProxy: "http://proxy.example:3128",
			want:       "",
		},
		{
			name:       "nil when no proxy variables are set",
			allowLocal: true,
			want:       "",
		},
	}

	for _, sc := range scenarios {
		t.Run(sc.name, func(t *testing.T) {
			cmd := exec.Command(os.Args[0], "-test.run", "^TestProxyFromEnvironmentUnlessBlocked$")
			env := append(os.Environ(),
				proxyScenarioEnv+"="+sc.name,
				proxyAllowEnv+"="+boolEnv(sc.allowLocal),
				proxyWantEnv+"="+sc.want,
			)
			// Strip inherited proxy variables, then set exactly this scenario's.
			// exec keeps the last duplicate, so the explicit values below win.
			for _, k := range []string{"HTTP_PROXY", "http_proxy", "HTTPS_PROXY", "https_proxy", "NO_PROXY", "no_proxy", "ALL_PROXY", "all_proxy"} {
				env = append(env, k+"=")
			}
			env = append(env,
				"HTTPS_PROXY="+sc.httpsProxy,
				"https_proxy="+sc.httpsProxyLower,
				"NO_PROXY="+sc.noProxy,
				"no_proxy="+sc.noProxy,
			)
			cmd.Env = env
			out, err := cmd.CombinedOutput()
			if err != nil {
				t.Fatalf("subprocess failed: %v\n%s", err, out)
			}
			if !strings.Contains(string(out), proxyOKMarker) {
				t.Fatalf("scenario did not complete: %s", out)
			}
		})
	}
}

func boolEnv(v bool) string {
	if v {
		return "1"
	}
	return "0"
}

// runProxyScenario runs one scenario inside the re-invoked test binary. The
// policy and proxy environment are fixed before any proxy lookup so the
// process-wide cache initializes with exactly this scenario.
func runProxyScenario(t *testing.T, scenario string, allowLocal bool, want string) {
	savedLocal := AllowLocalConnections()
	t.Cleanup(func() { SetAllowLocalConnections(savedLocal) })
	SetAllowLocalConnections(allowLocal)

	req, err := http.NewRequest(http.MethodGet, "https://target.example/x", http.NoBody)
	if err != nil {
		t.Fatalf("build request: %v", err)
	}
	u, err := ProxyFromEnvironmentUnlessBlocked(req)
	if err != nil {
		t.Fatalf("ProxyFromEnvironmentUnlessBlocked: %v", err)
	}
	got := ""
	if u != nil {
		got = u.Host
	}
	if got != want {
		t.Fatalf("scenario %q: got proxy host %q, want %q", scenario, got, want)
	}
	fmt.Println(proxyOKMarker)
}
