package utils

import (
	"net"
	"net/http/httptest"
	"testing"
)

// TestTrustPolicyStrictIgnoresPrivatePeerHeaders covers acceptance criterion 1:
// a client connecting from a private address cannot change its resolved IP by
// sending X-Forwarded-For.
func TestTrustPolicyStrictIgnoresPrivatePeerHeaders(t *testing.T) {
	for _, spoofed := range []string{"203.0.113.9", "198.51.100.7", "10.9.0.1"} {
		r := httptest.NewRequest("POST", "/api/auth/login", nil)
		r.RemoteAddr = "10.0.0.50:54321"
		r.Header.Set("X-Forwarded-For", spoofed)

		strict := TrustPolicy{UseProxy: true, Strict: true}
		if got := strict.ExtractClientIP(r); got != "10.0.0.50" {
			t.Fatalf("strict ExtractClientIP() with spoofed %q = %q, want socket peer 10.0.0.50", spoofed, got)
		}
	}

	// Legacy still accepts a public address supplied by a private peer.
	publicSpoof := httptest.NewRequest("POST", "/api/auth/login", nil)
	publicSpoof.RemoteAddr = "10.0.0.50:54321"
	publicSpoof.Header.Set("X-Forwarded-For", "203.0.113.9")
	legacy := TrustPolicy{UseProxy: true}
	if got := legacy.ExtractClientIP(publicSpoof); got != "203.0.113.9" {
		t.Fatalf("legacy ExtractClientIP() with public spoof = %q, want 203.0.113.9", got)
	}
}

// TestTrustPolicyStrictAttributesPrivateClientBehindListedProxy covers
// acceptance criterion 2: the proxy-appended real client is used even though it
// is a private address, as long as the proxy itself is listed.
func TestTrustPolicyStrictAttributesPrivateClientBehindListedProxy(t *testing.T) {
	proxy := net.ParseIP("203.0.113.10")
	strict := TrustPolicy{UseProxy: true, Strict: true, Additional: []net.IP{proxy}}

	for _, client := range []string{"10.0.0.50", "10.0.0.51"} {
		r := httptest.NewRequest("POST", "/api/auth/login", nil)
		r.RemoteAddr = "203.0.113.10:443"
		// The proxy appends the real client; the leading entry is attacker input.
		r.Header.Set("X-Forwarded-For", "1.2.3.4, "+client)

		if got := strict.ExtractClientIP(r); got != client {
			t.Fatalf("strict ExtractClientIP() = %q, want real client %q", got, client)
		}
	}
}

// TestTrustPolicyStrictTrustsLoopback documents the loopback exception: a local
// process can already read the process memory, so it may supply headers.
func TestTrustPolicyStrictTrustsLoopback(t *testing.T) {
	strict := TrustPolicy{UseProxy: true, Strict: true}
	r := httptest.NewRequest("POST", "/api/auth/login", nil)
	r.RemoteAddr = "127.0.0.1:54321"
	r.Header.Set("X-Forwarded-For", "203.0.113.7")

	if got := strict.ExtractClientIP(r); got != "203.0.113.7" {
		t.Fatalf("strict loopback ExtractClientIP() = %q, want 203.0.113.7", got)
	}
}

func TestTrustPolicyIsTrusted(t *testing.T) {
	listed := net.ParseIP("203.0.113.10")
	tests := []struct {
		name   string
		policy TrustPolicy
		ip     string
		want   bool
	}{
		{name: "proxy disabled trusts nothing", policy: TrustPolicy{UseProxy: false, Strict: true}, ip: "127.0.0.1", want: false},
		{name: "strict trusts loopback", policy: TrustPolicy{UseProxy: true, Strict: true}, ip: "127.0.0.1", want: true},
		{name: "strict rejects private", policy: TrustPolicy{UseProxy: true, Strict: true}, ip: "10.0.0.1", want: false},
		{name: "strict trusts listed proxy", policy: TrustPolicy{UseProxy: true, Strict: true, Additional: []net.IP{listed}}, ip: "203.0.113.10", want: true},
		{name: "legacy trusts private", policy: TrustPolicy{UseProxy: true}, ip: "10.0.0.1", want: true},
		{name: "legacy trusts link-local", policy: TrustPolicy{UseProxy: true}, ip: "169.254.1.1", want: true},
		{name: "legacy rejects public", policy: TrustPolicy{UseProxy: true}, ip: "203.0.113.9", want: false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := tc.policy.IsTrusted(net.ParseIP(tc.ip)); got != tc.want {
				t.Fatalf("IsTrusted(%s) = %v, want %v", tc.ip, got, tc.want)
			}
		})
	}
}

// TestTrustObserverDistinguishesPrivateClientFromUnlistedProxy covers the
// admin diagnostic input: a private peer without headers is a correctly
// identified client; a private peer sending headers is an unlisted proxy whose
// headers are ignored.
func TestTrustObserverDistinguishesPrivateClientFromUnlistedProxy(t *testing.T) {
	observer := NewTrustObserver()
	policy := TrustPolicy{UseProxy: true, Strict: true, Observer: observer}

	direct := httptest.NewRequest("POST", "/api/auth/login", nil)
	direct.RemoteAddr = "10.0.0.50:54321"
	if got := policy.ExtractClientIP(direct); got != "10.0.0.50" {
		t.Fatalf("direct private client = %q, want 10.0.0.50", got)
	}

	proxyish := httptest.NewRequest("POST", "/api/auth/login", nil)
	proxyish.RemoteAddr = "10.0.0.60:54321"
	proxyish.Header.Set("X-Forwarded-For", "203.0.113.9")
	if got := policy.ExtractClientIP(proxyish); got != "10.0.0.60" {
		t.Fatalf("unlisted proxy = %q, want socket peer 10.0.0.60", got)
	}

	byIP := make(map[string]PeerObservation)
	for _, obs := range observer.Snapshot() {
		byIP[obs.IP] = obs
	}
	if got := byIP["10.0.0.50"].Kind; got != PeerKindPrivateClient {
		t.Fatalf("10.0.0.50 kind = %q, want %q", got, PeerKindPrivateClient)
	}
	if got := byIP["10.0.0.60"].Kind; got != PeerKindUnlistedProxy {
		t.Fatalf("10.0.0.60 kind = %q, want %q", got, PeerKindUnlistedProxy)
	}
}

// TestTrustObserverIgnoresConfiguredAndPublicPeers keeps the diagnostic signal
// limited to unlisted private peers.
func TestTrustObserverIgnoresConfiguredAndPublicPeers(t *testing.T) {
	observer := NewTrustObserver()
	policy := TrustPolicy{UseProxy: true, Strict: true, Observer: observer}

	// A listed proxy is configured, not an unlisted peer.
	listed := httptest.NewRequest("POST", "/api/auth/login", nil)
	listed.RemoteAddr = "203.0.113.10:443"
	listed.Header.Set("X-Forwarded-For", "10.0.0.50")
	policy.Additional = []net.IP{net.ParseIP("203.0.113.10")}
	policy.ExtractClientIP(listed)

	// A public peer that sends no forwarding headers is an ordinary client, not
	// an unlisted proxy.
	public := httptest.NewRequest("POST", "/api/auth/login", nil)
	public.RemoteAddr = "198.51.100.10:443"
	policy.ExtractClientIP(public)

	if got := observer.Snapshot(); len(got) != 0 {
		t.Fatalf("observer recorded %d peers, want 0: %+v", len(got), got)
	}
}

// TestTrustObserverRecordsPublicUnlistedProxy covers the public-address upstream
// case: a public peer that sends forwarding headers must be observable, because
// strict ignores those headers and its clients collapse to its address.
func TestTrustObserverRecordsPublicUnlistedProxy(t *testing.T) {
	observer := NewTrustObserver()
	policy := TrustPolicy{UseProxy: true, Strict: true, Observer: observer}

	r := httptest.NewRequest("POST", "/api/auth/login", nil)
	r.RemoteAddr = "198.51.100.10:443"
	r.Header.Set("X-Forwarded-For", "203.0.113.9")
	if got := policy.ExtractClientIP(r); got != "198.51.100.10" {
		t.Fatalf("public unlisted proxy = %q, want socket peer 198.51.100.10", got)
	}

	got := observer.Snapshot()
	if len(got) != 1 || got[0].IP != "198.51.100.10" || got[0].Kind != PeerKindUnlistedProxy {
		t.Fatalf("public unlisted proxy observations = %+v, want one unlisted_proxy for 198.51.100.10", got)
	}
}

// TestTrustObserverIgnoresListedPrivateProxy guards the admin hint: an address
// already in ADDITIONAL_PROXIES must not be reported as unlisted.
func TestTrustObserverIgnoresListedPrivateProxy(t *testing.T) {
	observer := NewTrustObserver()
	policy := TrustPolicy{UseProxy: true, Strict: true, Additional: []net.IP{net.ParseIP("10.0.0.10")}, Observer: observer}

	r := httptest.NewRequest("POST", "/api/auth/login", nil)
	r.RemoteAddr = "10.0.0.10:443"
	r.Header.Set("X-Forwarded-For", "10.0.0.50")
	if got := policy.ExtractClientIP(r); got != "10.0.0.50" {
		t.Fatalf("listed proxy client = %q, want 10.0.0.50", got)
	}
	if got := observer.Snapshot(); len(got) != 0 {
		t.Fatalf("observer recorded a listed proxy: %+v", got)
	}
}

// TestTrustObserverPreviewsPeersWhileLegacyActive covers the migration preview:
// under legacy, private peers that send headers are currently trusted, but the
// observer still records them so an operator can build ADDITIONAL_PROXIES
// before switching to strict.
func TestTrustObserverPreviewsPeersWhileLegacyActive(t *testing.T) {
	observer := NewTrustObserver()
	policy := TrustPolicy{UseProxy: true, Observer: observer} // legacy

	r := httptest.NewRequest("POST", "/api/auth/login", nil)
	r.RemoteAddr = "10.0.0.60:54321"
	r.Header.Set("X-Forwarded-For", "10.0.0.60")
	if got := policy.ExtractClientIP(r); got != "10.0.0.60" {
		t.Fatalf("legacy private peer = %q, want 10.0.0.60", got)
	}

	got := observer.Snapshot()
	if len(got) != 1 || got[0].Kind != PeerKindUnlistedProxy {
		t.Fatalf("legacy preview = %+v, want one unlisted_proxy observation", got)
	}
}

// TestTrustObserverDetectsProtoOnlyForwarding covers a proxy that sets only
// X-Forwarded-Proto: it still behaves like a proxy and must be observable.
func TestTrustObserverDetectsProtoOnlyForwarding(t *testing.T) {
	observer := NewTrustObserver()
	policy := TrustPolicy{UseProxy: true, Strict: true, Observer: observer}

	r := httptest.NewRequest("POST", "/api/auth/login", nil)
	r.RemoteAddr = "10.0.0.60:54321"
	r.Header.Set("X-Forwarded-Proto", "https")
	policy.ExtractClientIP(r)

	got := observer.Snapshot()
	if len(got) != 1 || got[0].Kind != PeerKindUnlistedProxy {
		t.Fatalf("proto-only peer = %+v, want one unlisted_proxy observation", got)
	}
}

// TestExtractClientIPJoinsRepeatedForwardedHeaderLines covers repeated header
// fields. Header.Get returns only the first field, so the rightmost and most
// trustworthy entry would otherwise be hidden.
func TestExtractClientIPJoinsRepeatedForwardedHeaderLines(t *testing.T) {
	r := httptest.NewRequest("POST", "/api/auth/login", nil)
	r.RemoteAddr = "10.0.0.2:54321" // trusted proxy in legacy mode
	r.Header.Add("X-Forwarded-For", "203.0.113.9")
	r.Header.Add("X-Forwarded-For", "198.51.100.7")

	if got := ExtractClientIP(r, true, nil); got != "198.51.100.7" {
		t.Fatalf("ExtractClientIP() = %q, want rightmost joined entry 198.51.100.7", got)
	}
}

// TestPeerIPHandlesIPv6Brackets guards the HSTS/cookie/attribution agreement:
// the peer parser must strip the brackets a LastIndex(":") split would leave.
func TestPeerIPHandlesIPv6Brackets(t *testing.T) {
	r := httptest.NewRequest("GET", "/", nil)
	r.RemoteAddr = "[2001:db8::1]:54321"
	if got := PeerIP(r); got == nil || got.String() != "2001:db8::1" {
		t.Fatalf("PeerIP() = %v, want 2001:db8::1", got)
	}
}

// TestNewTrustPolicyReportsEffectiveAllowlist covers the diagnostic contract:
// the parsed allowlist is what is actually trusted, and tokens that are not
// literal IPs are kept separately instead of being silently dropped.
func TestNewTrustPolicyReportsEffectiveAllowlist(t *testing.T) {
	policy := NewTrustPolicy(true, true, []string{
		" 10.0.0.10 ",
		"",
		"203.0.113.10",
		"2001:0db8::1",
		"proxy.internal",
		"10.0.0.0/8",
	}, nil)

	want := []string{"10.0.0.10", "203.0.113.10", "2001:db8::1"}
	got := policy.ConfiguredProxies()
	if len(got) != len(want) {
		t.Fatalf("ConfiguredProxies() = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("ConfiguredProxies()[%d] = %q, want %q", i, got[i], want[i])
		}
	}

	invalid := policy.InvalidAdditional
	if len(invalid) != 2 || invalid[0] != "proxy.internal" || invalid[1] != "10.0.0.0/8" {
		t.Fatalf("InvalidAdditional = %v, want [proxy.internal 10.0.0.0/8]", invalid)
	}

	// An invalid token must never become a trusted proxy.
	if policy.IsTrusted(net.ParseIP("10.0.0.0")) {
		t.Fatal("invalid CIDR token must not be trusted")
	}
	// A valid token still is.
	if !policy.IsTrusted(net.ParseIP("10.0.0.10")) {
		t.Fatal("parsed allowlist entry must be trusted")
	}
}
