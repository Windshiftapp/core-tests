//go:build test

package database

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/binary"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/lib/pq"
)

func TestPostgresSSLModeNegotiation(t *testing.T) {
	for _, entry := range os.Environ() {
		key, _, _ := strings.Cut(entry, "=")
		if strings.HasPrefix(key, "PG") {
			t.Setenv(key, "")
		}
	}
	t.Setenv("HOME", t.TempDir())
	certificate, root := postgresTLSCertificate(t, "localhost", 1)
	_, unrelatedRoot := postgresTLSCertificate(t, "unrelated-root", 2)
	for _, tt := range []struct {
		name, mode, policy, host string
		trusted                  bool
		wantAttempts             []string
		wantError                string
	}{
		{name: "disable uses plaintext", mode: "disable", policy: "mixed", wantAttempts: []string{"plaintext"}},
		{name: "disable never upgrades to TLS", mode: "disable", policy: "tls-only", wantAttempts: []string{"plaintext-rejected"}, wantError: "plaintext-rejected"},
		{name: "allow starts with plaintext", mode: "allow", policy: "mixed", wantAttempts: []string{"plaintext"}},
		{name: "allow falls back to TLS", mode: "allow", policy: "tls-only", wantAttempts: []string{"plaintext-rejected", "tls"}},
		{name: "prefer starts with TLS", mode: "prefer", policy: "mixed", wantAttempts: []string{"tls"}},
		{name: "prefer falls back to plaintext", mode: "prefer", policy: "plaintext-only", wantAttempts: []string{"tls-rejected", "plaintext"}},
		{name: "require uses TLS without verifying an untrusted certificate", mode: "require", policy: "mixed", wantAttempts: []string{"tls"}},
		{name: "require never falls back to plaintext", mode: "require", policy: "plaintext-only", wantAttempts: []string{"tls-rejected"}, wantError: "no-tls"},
		{name: "verify-ca never falls back to plaintext", mode: "verify-ca", policy: "plaintext-only", trusted: true, wantAttempts: []string{"tls-rejected"}, wantError: "no-tls"},
		{name: "verify-full never falls back to plaintext", mode: "verify-full", policy: "plaintext-only", trusted: true, wantAttempts: []string{"tls-rejected"}, wantError: "no-tls"},
		{name: "verify-ca accepts trusted CA without matching hostname", mode: "verify-ca", policy: "mixed", host: "wrong.example", trusted: true, wantAttempts: []string{"tls"}},
		{name: "verify-full accepts trusted matching hostname", mode: "verify-full", policy: "mixed", trusted: true, wantAttempts: []string{"tls"}},
		{name: "verify-full rejects wrong hostname", mode: "verify-full", policy: "mixed", host: "wrong.example", trusted: true, wantAttempts: []string{"tls"}, wantError: "hostname"},
		{name: "verify-ca rejects untrusted CA", mode: "verify-ca", policy: "mixed", wantAttempts: []string{"tls"}, wantError: "untrusted"},
		{name: "verify-full rejects untrusted CA", mode: "verify-full", policy: "mixed", wantAttempts: []string{"tls"}, wantError: "untrusted"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			peer := &postgresSSLPeer{policy: tt.policy, certificate: certificate}
			t.Cleanup(peer.close)
			host := tt.host
			if host == "" {
				host = "localhost"
			}
			rootPath := ""
			if tt.mode == "verify-ca" || tt.mode == "verify-full" {
				rootPath = unrelatedRoot
			}
			if tt.trusted {
				rootPath = root
			}
			dsn := fmt.Sprintf("host=%s user=windshift dbname=windshift sslmode=%s sslrootcert='%s' sslcert='' sslkey='' connect_timeout=5", host, tt.mode, rootPath)
			connector, err := pq.NewConnector(dsn)
			if err != nil {
				t.Fatal(err)
			}
			connector.Dialer(peer)
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			conn, err := connector.Connect(ctx)
			if err == nil {
				if closeErr := conn.Close(); closeErr != nil {
					t.Fatal(closeErr)
				}
			}
			switch tt.wantError {
			case "":
				if err != nil {
					t.Fatalf("connection failed: %v", err)
				}
			case "no-tls":
				if !errors.Is(err, pq.ErrSSLNotSupported) {
					t.Fatalf("error = %v, want ErrSSLNotSupported", err)
				}
			case "plaintext-rejected":
				var serverError *pq.Error
				if !errors.As(err, &serverError) || serverError.Code != "28000" {
					t.Fatalf("error = %v, want PostgreSQL denial code 28000", err)
				}
			case "hostname":
				var hostnameError x509.HostnameError
				if !errors.As(err, &hostnameError) {
					t.Fatalf("error = %v, want hostname verification failure", err)
				}
			case "untrusted":
				var authorityError x509.UnknownAuthorityError
				if !errors.As(err, &authorityError) {
					t.Fatalf("error = %v, want unknown certificate authority", err)
				}
			}
			peer.mu.Lock()
			attempts := append([]string(nil), peer.attempts...)
			peer.mu.Unlock()
			if !reflect.DeepEqual(attempts, tt.wantAttempts) {
				t.Fatalf("connection attempts = %v, want %v", attempts, tt.wantAttempts)
			}
		})
	}
}

func postgresTLSCertificate(t *testing.T, name string, scalar byte) (tls.Certificate, string) {
	t.Helper()
	curve := elliptic.P256()
	x, y := curve.ScalarBaseMult([]byte{scalar})
	key := &ecdsa.PrivateKey{PublicKey: ecdsa.PublicKey{Curve: curve, X: x, Y: y}, D: big.NewInt(int64(scalar))}
	cert := &x509.Certificate{
		SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: name}, DNSNames: []string{name},
		NotBefore: time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC), NotAfter: time.Date(2100, 1, 1, 0, 0, 0, 0, time.UTC),
		IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign | x509.KeyUsageDigitalSignature,
		ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	der, err := x509.CreateCertificate(rand.Reader, cert, cert, key.Public(), key)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "root.crt")
	if err := os.WriteFile(path, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), 0600); err != nil {
		t.Fatal(err)
	}
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key}, path
}

// This protocol peer exercises real driver startup and TLS handshakes, not
// application state. No PostgreSQL schema or database fixtures are needed.
type postgresSSLPeer struct {
	policy      string
	certificate tls.Certificate
	mu          sync.Mutex
	attempts    []string
	sockets     []net.Conn
	wg          sync.WaitGroup
}

func (p *postgresSSLPeer) Dial(network, address string) (net.Conn, error) {
	return p.DialContext(context.Background(), network, address)
}

func (p *postgresSSLPeer) DialTimeout(network, address string, _ time.Duration) (net.Conn, error) {
	return p.Dial(network, address)
}

func (p *postgresSSLPeer) DialContext(_ context.Context, _, _ string) (net.Conn, error) {
	client, server := net.Pipe()
	p.mu.Lock()
	p.sockets = append(p.sockets, client, server)
	p.mu.Unlock()
	p.wg.Add(1)
	go func() {
		defer p.wg.Done()
		defer server.Close()
		p.serve(server)
	}()
	return client, nil
}

func (p *postgresSSLPeer) record(attempt string) {
	p.mu.Lock()
	p.attempts = append(p.attempts, attempt)
	p.mu.Unlock()
}

func (p *postgresSSLPeer) close() {
	for _, socket := range p.sockets {
		_ = socket.Close()
	}
	p.wg.Wait()
}

func (p *postgresSSLPeer) serve(conn net.Conn) {
	var header [8]byte
	if _, err := io.ReadFull(conn, header[:]); err != nil {
		return
	}
	if binary.BigEndian.Uint32(header[4:]) == 80877103 {
		if p.policy == "plaintext-only" {
			p.record("tls-rejected")
			_, _ = conn.Write([]byte{'N'})
			return
		}
		p.record("tls")
		if _, err := conn.Write([]byte{'S'}); err != nil {
			return
		}
		encrypted := tls.Server(conn, &tls.Config{Certificates: []tls.Certificate{p.certificate}, MinVersion: tls.VersionTLS12})
		if err := encrypted.Handshake(); err != nil {
			return
		}
		conn = encrypted
		if _, err := io.ReadFull(conn, header[:]); err != nil {
			return
		}
	} else if p.policy == "tls-only" {
		p.record("plaintext-rejected")
	} else {
		p.record("plaintext")
	}
	length := int64(binary.BigEndian.Uint32(header[:4]))
	if length < 8 || length > 65536 {
		return
	}
	if _, err := io.CopyN(io.Discard, conn, length-8); err != nil {
		return
	}
	if _, encrypted := conn.(*tls.Conn); !encrypted && p.policy == "tls-only" {
		postgresPeerMessage(conn, 'E', []byte("SFATAL\x00C28000\x00Mplaintext connections rejected\x00\x00"))
		return
	}
	postgresPeerMessage(conn, 'R', []byte{0, 0, 0, 0})
	postgresPeerMessage(conn, 'S', []byte("server_version\x0017.0\x00"))
	postgresPeerMessage(conn, 'S', []byte("standard_conforming_strings\x00on\x00"))
	postgresPeerMessage(conn, 'Z', []byte{'I'})
	_, _ = io.Copy(io.Discard, conn)
}

func postgresPeerMessage(conn net.Conn, kind byte, body []byte) {
	header := make([]byte, 5)
	header[0] = kind
	binary.BigEndian.PutUint32(header[1:], uint32(len(body)+4))
	_, _ = conn.Write(append(header, body...))
}
