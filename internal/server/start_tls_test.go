//go:build test

package server

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"math/big"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"windshift/internal/health"
	"windshift/internal/internalhttp"
)

// TestStartFailsSynchronouslyOnInvalidTLSFiles pins WI-2095: a missing,
// malformed or mismatched key pair must fail Start instead of leaving a process
// alive without a working HTTPS listener.
func TestStartFailsSynchronouslyOnInvalidTLSFiles(t *testing.T) {
	dir := t.TempDir()
	certPath, keyPath := writeTestTLSPair(t)
	mismatchedKeyPath, _ := writeTestTLSPair(t)

	garbagePath := filepath.Join(dir, "garbage.pem")
	if err := os.WriteFile(garbagePath, []byte("not a pem file"), 0o600); err != nil {
		t.Fatalf("write garbage: %v", err)
	}

	tests := []struct {
		name     string
		certPath string
		keyPath  string
	}{
		{name: "missing files", certPath: filepath.Join(dir, "nope-cert.pem"), keyPath: filepath.Join(dir, "nope-key.pem")},
		{name: "malformed cert", certPath: garbagePath, keyPath: keyPath},
		{name: "mismatched pair", certPath: certPath, keyPath: mismatchedKeyPath},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := &Server{
				config:     Config{Port: "0", TLSCertPath: tt.certPath, TLSKeyPath: tt.keyPath},
				httpServer: &http.Server{},
			}
			err := s.Start()
			if err == nil {
				_ = s.httpServer.Close()
				t.Fatal("Start succeeded with an invalid TLS key pair")
			}
			if s.started {
				t.Fatal("server reported started after a TLS load failure")
			}
			if s.listener != nil {
				if _, acceptErr := s.listener.Accept(); acceptErr == nil {
					t.Fatal("listener still accepting after a TLS load failure")
				}
			}
		})
	}
}

// TestStartSucceedsWithValidTLSPair proves a valid pair still starts the HTTPS
// listener.
func TestStartSucceedsWithValidTLSPair(t *testing.T) {
	certPath, keyPath := writeTestTLSPair(t)
	s := &Server{
		config:     Config{Port: "0", TLSCertPath: certPath, TLSKeyPath: keyPath},
		httpServer: &http.Server{Handler: http.NotFoundHandler()},
	}
	if err := s.Start(); err != nil {
		t.Fatalf("Start with a valid TLS pair: %v", err)
	}
	t.Cleanup(func() { _ = s.httpServer.Close() })

	if !s.started {
		t.Fatal("server did not report started")
	}
	if s.actualPort == 0 {
		t.Fatal("server did not bind a port")
	}
}

func TestHealthProbeWithKeyBeforeCertificateBundle(t *testing.T) {
	certPath, keyPath := writeTestTLSPair(t)
	cert, err := os.ReadFile(certPath)
	if err != nil {
		t.Fatal(err)
	}
	key, err := os.ReadFile(keyPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(certPath, append(key, cert...), 0o600); err != nil {
		t.Fatal(err)
	}
	s := &Server{
		config: Config{Port: "0", TLSCertPath: certPath, TLSKeyPath: keyPath},
		httpServer: &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != "/readyz" {
				http.NotFound(w, r)
				return
			}
			w.WriteHeader(http.StatusOK)
		})},
	}
	if err := s.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.httpServer.Close() })
	client, err := internalhttp.Client(certPath, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(client.CloseIdleConnections)
	if err := health.Probe(context.Background(), client, internalhttp.BaseURL("", strconv.Itoa(s.Port()), "", true)+"/readyz"); err != nil {
		t.Fatal(err)
	}
}

// writeTestTLSPair writes a fresh self-signed certificate and key as PEM files
// and returns their paths.
func writeTestTLSPair(t *testing.T) (certPath, keyPath string) {
	t.Helper()

	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatalf("generate key: %v", err)
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      pkix.Name{CommonName: "localhost"},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(time.Hour),
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		DNSNames:     []string{"localhost"},
		IPAddresses:  []net.IP{net.ParseIP("127.0.0.1")},
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatalf("create certificate: %v", err)
	}
	keyDER, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		t.Fatalf("marshal key: %v", err)
	}

	dir := t.TempDir()
	certPath = filepath.Join(dir, "cert.pem")
	keyPath = filepath.Join(dir, "key.pem")
	if err := os.WriteFile(certPath, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), 0o600); err != nil {
		t.Fatalf("write cert: %v", err)
	}
	if err := os.WriteFile(keyPath, pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: keyDER}), 0o600); err != nil {
		t.Fatalf("write key: %v", err)
	}
	return certPath, keyPath
}
