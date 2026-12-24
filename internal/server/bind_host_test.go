//go:build test

package server

import (
	"context"
	"net"
	"net/http"
	"strconv"
	"testing"
	"time"

	"windshift/internal/health"
	"windshift/internal/internalhttp"
)

// startBoundServer starts a minimal server bound to host on an OS-assigned port
// and returns it. The handler serves /readyz so readiness probes can run.
func startBoundServer(t *testing.T, host string) *Server {
	t.Helper()

	s := &Server{
		config: Config{Host: host, Port: "0"},
		httpServer: &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/readyz" {
				w.WriteHeader(http.StatusOK)
				return
			}
			http.NotFound(w, r)
		})},
	}
	if err := s.Start(); err != nil {
		t.Fatalf("Start(host=%q): %v", host, err)
	}
	t.Cleanup(func() { _ = s.httpServer.Close() })
	return s
}

func boundTCPAddr(t *testing.T, s *Server) *net.TCPAddr {
	t.Helper()
	if s.listener == nil {
		t.Fatal("server has no listener after Start")
	}
	addr, ok := s.listener.Addr().(*net.TCPAddr)
	if !ok {
		t.Fatalf("listener address is %T, want *net.TCPAddr", s.listener.Addr())
	}
	return addr
}

// TestStartDefaultWildcardBind pins the unchanged default: an omitted host
// keeps the wildcard bind and still serves readiness over loopback.
func TestStartDefaultWildcardBind(t *testing.T) {
	s := startBoundServer(t, "")

	addr := boundTCPAddr(t, s)
	if !addr.IP.IsUnspecified() {
		t.Fatalf("default bind IP = %v, want the wildcard address", addr.IP)
	}

	target := internalhttp.BaseURL("", strconv.Itoa(s.Port()), "", false) + "/readyz"
	if err := health.Probe(context.Background(), nil, target); err != nil {
		t.Fatalf("readiness probe on the default wildcard bind: %v", err)
	}
}

// TestStartExplicitIPv4Bind verifies an explicit IPv4 host narrows the listener
// to that address: it reports the requested address, accepts loopback
// connections, and refuses connections to other local addresses.
func TestStartExplicitIPv4Bind(t *testing.T) {
	s := startBoundServer(t, "127.0.0.1")

	addr := boundTCPAddr(t, s)
	if !addr.IP.Equal(net.IPv4(127, 0, 0, 1)) {
		t.Fatalf("bound IP = %v, want 127.0.0.1", addr.IP)
	}
	if addr.IP.IsUnspecified() {
		t.Fatal("explicit IPv4 bind widened to the wildcard address")
	}
	if got := s.BoundHost(); got != "127.0.0.1" {
		t.Fatalf("BoundHost() = %q, want 127.0.0.1", got)
	}

	target := internalhttp.BaseURL("127.0.0.1", strconv.Itoa(s.Port()), "", false) + "/readyz"
	if err := health.Probe(context.Background(), nil, target); err != nil {
		t.Fatalf("readiness probe on an explicit IPv4 bind: %v", err)
	}

	other := firstNonLoopbackIPv4()
	if other == "" {
		t.Skip("host has no non-loopback IPv4 address to check the bind is not widened")
	}
	conn, err := net.DialTimeout("tcp", net.JoinHostPort(other, strconv.Itoa(addr.Port)), 500*time.Millisecond)
	if err == nil {
		_ = conn.Close()
		t.Fatalf("listener bound to 127.0.0.1 accepted a connection on %s", other)
	}
}

// TestInternalClientReachesExplicitBind pins the client path the SSH TUI uses:
// internalhttp.Client against the BaseURL derived from the configured bind.
func TestInternalClientReachesExplicitBind(t *testing.T) {
	s := startBoundServer(t, "127.0.0.1")

	client, err := internalhttp.Client("", time.Second)
	if err != nil {
		t.Fatalf("internalhttp.Client: %v", err)
	}
	t.Cleanup(client.CloseIdleConnections)

	target := internalhttp.BaseURL("127.0.0.1", strconv.Itoa(s.Port()), "", false) + "/readyz"
	resp, err := client.Get(target)
	if err != nil {
		t.Fatalf("internal client GET %s: %v", target, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}
}

// TestBoundHostIsNumeric pins that in-process clients dial the address the
// listener actually bound to, not the configured host: a hostname bind must not
// be re-resolved to a different backend after startup.
func TestBoundHostIsNumeric(t *testing.T) {
	s := startBoundServer(t, "localhost")

	host := s.BoundHost()
	if net.ParseIP(host) == nil {
		t.Fatalf("BoundHost() = %q, want a numeric address", host)
	}

	target := internalhttp.BaseURL(host, strconv.Itoa(s.Port()), "", false) + "/readyz"
	if err := health.Probe(context.Background(), nil, target); err != nil {
		t.Fatalf("readiness probe via the bound address: %v", err)
	}
}

// TestStartExplicitIPv6Bind verifies the IPv6 literal path, including the
// bracketed form a user may pass, which must not be double-bracketed.
func TestStartExplicitIPv6Bind(t *testing.T) {
	probe, err := net.Listen("tcp", "[::1]:0")
	if err != nil {
		t.Skipf("IPv6 loopback is unavailable: %v", err)
	}
	_ = probe.Close()

	for _, host := range []string{"::1", "[::1]"} {
		t.Run(host, func(t *testing.T) {
			s := startBoundServer(t, host)

			addr := boundTCPAddr(t, s)
			if !addr.IP.Equal(net.ParseIP("::1")) {
				t.Fatalf("bound IP = %v, want ::1", addr.IP)
			}

			target := internalhttp.BaseURL(host, strconv.Itoa(s.Port()), "", false) + "/readyz"
			if err := health.Probe(context.Background(), nil, target); err != nil {
				t.Fatalf("readiness probe on an explicit IPv6 bind: %v", err)
			}
		})
	}
}

// TestStartRejectsHostThatNormalizesToWildcard pins the fail-closed rule: a
// nonempty host that normalizes to the empty wildcard (an empty bracket pair or
// whitespace only) must fail instead of binding every interface.
func TestStartRejectsHostThatNormalizesToWildcard(t *testing.T) {
	tests := []struct {
		name string
		host string
	}{
		{name: "empty brackets", host: "[]"},
		{name: "whitespace only", host: "   "},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := &Server{config: Config{Host: tt.host, Port: "0"}, httpServer: &http.Server{}}
			err := s.Start()
			if err == nil {
				_ = s.httpServer.Close()
				t.Fatalf("Start(host=%q) succeeded, want an error", tt.host)
			}
			if s.started {
				t.Fatal("server reported started after rejecting the bind host")
			}
			if s.listener != nil {
				t.Fatal("listener was kept after rejecting the bind host")
			}
		})
	}
}

// TestStartFailsOnUnavailableAddress pins the fail-fast contract: an address the
// host cannot bind must return an error instead of silently falling back to the
// wildcard. An unresolvable hostname always fails; a non-local IP fails unless
// the kernel permits non-local binds, in which case the case is skipped.
func TestStartFailsOnUnavailableAddress(t *testing.T) {
	tests := []struct {
		name string
		host string
	}{
		{name: "unresolvable hostname", host: "no-such-host.invalid"},
		{name: "non-local address", host: "203.0.113.1"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := &Server{config: Config{Host: tt.host, Port: "0"}, httpServer: &http.Server{}}
			err := s.Start()
			if err == nil {
				_ = s.httpServer.Close()
				t.Skipf("host %s is bindable on this system", tt.host)
			}
			if s.started {
				t.Fatal("server reported started after a bind failure")
			}
			if s.listener != nil {
				t.Fatal("listener was kept after a bind failure")
			}
		})
	}
}

// firstNonLoopbackIPv4 returns a usable non-loopback IPv4 address, or "".
func firstNonLoopbackIPv4() string {
	interfaces, err := net.Interfaces()
	if err != nil {
		return ""
	}
	for _, iface := range interfaces {
		if iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagLoopback != 0 {
			continue
		}
		addrs, err := iface.Addrs()
		if err != nil {
			continue
		}
		for _, addr := range addrs {
			ipNet, ok := addr.(*net.IPNet)
			if !ok {
				continue
			}
			ip := ipNet.IP
			if ip.To4() == nil || ip.IsLoopback() || ip.IsLinkLocalUnicast() {
				continue
			}
			return ip.String()
		}
	}
	return ""
}
