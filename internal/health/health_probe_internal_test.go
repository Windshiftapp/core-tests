//go:build test

package health

import (
	"context"
	"encoding/pem"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"windshift/internal/internalhttp"
)

// TestProbeAgainstDirectTLSListener pins the direct-TLS healthcheck path: the
// loopback probe must succeed against the listener's self-signed certificate
// when that certificate is the pinned internal one.
func TestProbeAgainstDirectTLSListener(t *testing.T) {
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	certPath := filepath.Join(t.TempDir(), "cert.pem")
	pemBytes := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: server.Certificate().Raw})
	if err := os.WriteFile(certPath, pemBytes, 0o600); err != nil {
		t.Fatalf("write cert: %v", err)
	}
	client, err := internalhttp.Client(certPath, time.Second)
	if err != nil {
		t.Fatalf("internalhttp.Client: %v", err)
	}

	if err := Probe(context.Background(), client, server.URL); err != nil {
		t.Fatalf("Probe against a direct-TLS listener: %v", err)
	}
}
