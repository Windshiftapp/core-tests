package tests

import (
	"fmt"
	"net/http"
	"testing"

	"windshift/internal/server"
)

// TestStrictProxyTrustAttributesPrivateClientBehindProxy covers the private-range
// residual of WI-1854 under the strict opt-in. The socket peer is loopback
// (always trusted), so the proxy-appended chain is walked: the first untrusted
// hop from the right is the client, even when it is a private address. A client
// that rotates a leading public entry still resolves to the same real client,
// and a different real client keeps its own lockout bucket.
func TestStrictProxyTrustAttributesPrivateClientBehindProxy(t *testing.T) {
	if testing.Short() {
		t.Skip("Skipping integration test in short mode")
	}

	cases := []struct {
		name      string
		forwarded func(i int) string
	}{
		{
			name: "proxy appends the private client",
			forwarded: func(int) string {
				return "10.0.0.50"
			},
		},
		{
			name: "attacker rotates a leading public entry",
			forwarded: func(i int) string {
				return fmt.Sprintf("203.0.113.%d, 10.0.0.50", (i%250)+1)
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			testServer, cleanup := StartTestServerWithConfig(t, GetDBType(), func(cfg *server.Config) {
				cfg.UseProxy = true
				cfg.ProxyTrustMode = "strict"
			})
			defer cleanup()
			CreateBearerToken(t, testServer)

			// Drive client 10.0.0.50 into lockout. Rotating the leading entry
			// must not reset its bucket.
			locked := false
			for i := 0; i < 12; i++ {
				resp := makeRequest(t, http.MethodPost, testServer.APIBase+"/auth/login", "", map[string]string{
					"email_or_username": "admin",
					"password":          fmt.Sprintf("wrong-%d", i),
				}, map[string]string{"X-Forwarded-For": tc.forwarded(i)})
				status := resp.StatusCode
				resp.Body.Close()
				if status == http.StatusTooManyRequests {
					locked = true
					break
				}
			}
			if !locked {
				t.Fatal("rotating the leading X-Forwarded-For entry bypassed the lockout for the private client")
			}

			// A distinct private client behind the same proxy is not locked out.
			other := makeRequest(t, http.MethodPost, testServer.APIBase+"/auth/login", "", map[string]string{
				"email_or_username": "admin",
				"password":          "wrong-other",
			}, map[string]string{"X-Forwarded-For": "10.0.0.51"})
			otherStatus := other.StatusCode
			other.Body.Close()
			if otherStatus == http.StatusTooManyRequests {
				t.Fatal("a distinct LAN client shared the first client's lockout bucket")
			}
		})
	}
}
