//go:build test

package internalhttp

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"math/big"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// TestBaseURL pins the internal URL for the deployment shapes the TUI and
// healthcheck must handle: plain HTTP, reverse-proxy TLS termination (still
// plain HTTP internally), direct TLS, a configured context path, and explicit
// IPv4/IPv6/wildcard binds.
func TestBaseURL(t *testing.T) {
	tests := []struct {
		name        string
		host        string
		port        string
		contextPath string
		directTLS   bool
		want        string
	}{
		{name: "defaults", want: "http://127.0.0.1:8080"},
		{name: "custom port", port: "9090", want: "http://127.0.0.1:9090"},
		{name: "context path", port: "9090", contextPath: "/windshift/", want: "http://127.0.0.1:9090/windshift"},
		{name: "root context path", port: "9090", contextPath: "/", want: "http://127.0.0.1:9090"},
		{name: "direct TLS", port: "9443", directTLS: true, want: "https://127.0.0.1:9443"},
		{name: "direct TLS with context path", port: "9443", contextPath: "/audit", directTLS: true, want: "https://127.0.0.1:9443/audit"},
		{name: "explicit IPv4 bind", host: "10.8.0.4", port: "9090", want: "http://10.8.0.4:9090"},
		{name: "IPv4 wildcard resolves to loopback", host: "0.0.0.0", port: "9090", want: "http://127.0.0.1:9090"},
		{name: "IPv6 bind", host: "::1", port: "9090", want: "http://[::1]:9090"},
		{name: "bracketed IPv6 bind", host: "[::1]", port: "9090", want: "http://[::1]:9090"},
		{name: "IPv6 wildcard resolves to loopback", host: "::", port: "9090", want: "http://[::1]:9090"},
		{name: "hostname bind", host: "windshift.internal", port: "9090", want: "http://windshift.internal:9090"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := BaseURL(tt.host, tt.port, tt.contextPath, tt.directTLS); got != tt.want {
				t.Fatalf("BaseURL() = %q, want %q", got, tt.want)
			}
		})
	}
}

// TestHostForDial pins the wildcard-to-loopback resolution, including the IP
// family: an IPv6 wildcard must not resolve to the IPv4 loopback.
func TestHostForDial(t *testing.T) {
	tests := []struct {
		name string
		bind string
		want string
	}{
		{name: "empty is the wildcard bind", want: "127.0.0.1"},
		{name: "whitespace is the wildcard bind", bind: "   ", want: "127.0.0.1"},
		{name: "IPv4 wildcard", bind: "0.0.0.0", want: "127.0.0.1"},
		{name: "IPv6 wildcard", bind: "::", want: "::1"},
		{name: "bracketed IPv6 wildcard", bind: "[::]", want: "::1"},
		{name: "explicit IPv4", bind: "10.8.0.4", want: "10.8.0.4"},
		{name: "explicit IPv6", bind: "::1", want: "::1"},
		{name: "IPv6 with zone", bind: "fe80::1%eth0", want: "fe80::1%eth0"},
		{name: "hostname passes through", bind: "windshift.internal", want: "windshift.internal"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := HostForDial(tt.bind); got != tt.want {
				t.Fatalf("HostForDial(%q) = %q, want %q", tt.bind, got, tt.want)
			}
		})
	}
}

// TestClientDisablesProxy pins the direct-connection contract: the internal
// client must not honor HTTP_PROXY/HTTPS_PROXY, so a non-loopback bind is
// dialed directly instead of through an outbound proxy.
func TestClientDisablesProxy(t *testing.T) {
	for _, certPath := range []string{"", writeSelfSignedCert(t)} {
		client, err := Client(certPath, time.Second)
		if err != nil {
			t.Fatalf("Client(%q): %v", certPath, err)
		}
		transport, ok := client.Transport.(*http.Transport)
		if !ok {
			t.Fatalf("Transport is %T, want *http.Transport", client.Transport)
		}
		if transport.Proxy != nil {
			t.Fatalf("Client(%q) honors proxy environment variables", certPath)
		}
	}
}

// TestProbeClientSelection pins the healthcheck client choice: a pinned
// certificate always wins; an inferred listener probe is proxy-disabled; an
// explicitly supplied remote URL keeps the proxy-aware default client.
func TestProbeClientSelection(t *testing.T) {
	certPath := writeSelfSignedCert(t)
	for _, explicit := range []bool{false, true} {
		client, err := ProbeClient(explicit, certPath, time.Second)
		if err != nil {
			t.Fatalf("ProbeClient(explicit=%v, pinned): %v", explicit, err)
		}
		transport, ok := client.Transport.(*http.Transport)
		if !ok || transport.TLSClientConfig == nil || transport.Proxy != nil {
			t.Fatalf("explicit=%v: want the pinned proxy-disabled client", explicit)
		}
	}

	inferred, err := ProbeClient(false, "", time.Second)
	if err != nil {
		t.Fatal(err)
	}
	transport, ok := inferred.Transport.(*http.Transport)
	if !ok || transport.Proxy != nil {
		t.Fatal("inferred probe client must not honor proxy environment variables")
	}

	explicit, err := ProbeClient(true, "", time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if explicit != http.DefaultClient {
		t.Fatal("explicit remote target must keep the proxy-aware default client")
	}
}

// TestBaseURLScopedIPv6RoundTrips pins the URL serialization for an IPv6 zone:
// the listener address carries a raw "%eth0", while the URL and the parsed
// request must carry the escaped "%25" form that net/http accepts.
func TestBaseURLScopedIPv6RoundTrips(t *testing.T) {
	got := BaseURL("fe80::1%eth0", "8080", "/readyz", false)
	if !strings.Contains(got, "%25eth0") {
		t.Fatalf("BaseURL = %q, want the zone escaped as %%25", got)
	}
	req, err := http.NewRequest(http.MethodGet, got, nil)
	if err != nil {
		t.Fatalf("http.NewRequest(%q): %v", got, err)
	}
	if req.URL.Host != "[fe80::1%eth0]:8080" {
		t.Fatalf("parsed host = %q, want [fe80::1%%eth0]:8080", req.URL.Host)
	}
	if req.URL.Path != "/readyz" {
		t.Fatalf("parsed path = %q, want /readyz", req.URL.Path)
	}
}

func TestClientWithoutCertificateIsPlain(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	client, err := Client("", time.Second)
	if err != nil {
		t.Fatalf("Client: %v", err)
	}
	resp, err := client.Get(server.URL)
	if err != nil {
		t.Fatalf("plain client GET: %v", err)
	}
	_ = resp.Body.Close()
}

// TestClientPinsConfiguredCertificate pins the direct-TLS trust model: the
// internal client accepts the listener whose leaf certificate is the configured
// one and rejects any other certificate, without disabling verification
// globally.
func TestClientPinsConfiguredCertificate(t *testing.T) {
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	certPath := filepath.Join(t.TempDir(), "cert.pem")
	pemBytes := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: server.Certificate().Raw})
	if err := os.WriteFile(certPath, pemBytes, 0o600); err != nil {
		t.Fatalf("write cert: %v", err)
	}

	client, err := Client(certPath, time.Second)
	if err != nil {
		t.Fatalf("Client: %v", err)
	}
	resp, err := client.Get(server.URL)
	if err != nil {
		t.Fatalf("pinned client rejected the matching listener: %v", err)
	}
	_ = resp.Body.Close()

	// httptest reuses one package-level certificate, so a second httptest TLS
	// server would present the same leaf. Pin a freshly generated certificate
	// instead to prove a mismatch is rejected.
	otherClient, err := Client(writeSelfSignedCert(t), time.Second)
	if err != nil {
		t.Fatalf("Client (other cert): %v", err)
	}
	if resp, err := otherClient.Get(server.URL); err == nil {
		_ = resp.Body.Close()
		t.Fatal("pinned client accepted a listener with a different certificate")
	}
}

func TestClientRejectsUnreadableCertificate(t *testing.T) {
	if _, err := Client(filepath.Join(t.TempDir(), "missing.pem"), time.Second); err == nil {
		t.Fatal("Client accepted a missing certificate path")
	}
}

func TestClientCertificatePEMLayouts(t *testing.T) {
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(server.Close)
	cert := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: server.Certificate().Raw})
	keyDER, err := x509.MarshalPKCS8PrivateKey(server.TLS.Certificates[0].PrivateKey)
	if err != nil {
		t.Fatal(err)
	}
	key := pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: keyDER})
	other, err := os.ReadFile(writeSelfSignedCert(t))
	if err != nil {
		t.Fatal(err)
	}
	for _, tt := range []struct {
		name      string
		contents  string
		wantError string
	}{
		{name: "certificate only", contents: string(cert)},
		{name: "certificate chain", contents: string(cert) + string(other)},
		{name: "key before certificate", contents: string(key) + string(cert)},
		{name: "key and certificate chain", contents: string(key) + string(cert) + string(other)},
		{name: "certificate before key", contents: string(cert) + string(key)},
		{name: "key only", contents: string(key), wantError: "has no PEM certificate block"},
		{name: "not PEM", contents: "invalid", wantError: "has no PEM certificate block"},
		{name: "invalid certificate", contents: string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: []byte("invalid")})), wantError: "parse internal TLS certificate"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "bundle.pem")
			if err := os.WriteFile(path, []byte(tt.contents), 0o600); err != nil {
				t.Fatal(err)
			}
			client, err := Client(path, time.Second)
			if tt.wantError != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantError) {
					t.Fatalf("Client error = %v, want %q", err, tt.wantError)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(client.CloseIdleConnections)
			resp, err := client.Get(server.URL)
			if err != nil {
				t.Fatal(err)
			}
			defer resp.Body.Close()
			if resp.StatusCode != http.StatusOK {
				t.Fatalf("status = %d, want 200", resp.StatusCode)
			}
		})
	}
}

// writeSelfSignedCert writes a self-signed certificate unrelated to any
// httptest server and returns its path.
func writeSelfSignedCert(t *testing.T) string {
	t.Helper()

	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatalf("generate key: %v", err)
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(time.Now().UnixNano()),
		Subject:      pkix.Name{CommonName: "unrelated"},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(time.Hour),
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatalf("create certificate: %v", err)
	}
	path := filepath.Join(t.TempDir(), "unrelated.pem")
	if err := os.WriteFile(path, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), 0o600); err != nil {
		t.Fatalf("write cert: %v", err)
	}
	return path
}
