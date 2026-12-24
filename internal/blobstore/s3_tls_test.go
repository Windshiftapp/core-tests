//go:build test

package blobstore

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"windshift/internal/utils"
)

// TestS3ClientHonorsOutboundTLSVerificationPolicy pins the TLS half of the S3
// client: the shared outbound policy must reach the client the backend uses, so
// TLS_SKIP_VERIFY=true accepts a self-signed endpoint while the default still
// rejects an untrusted certificate.
func TestS3ClientHonorsOutboundTLSVerificationPolicy(t *testing.T) {
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	savedSkip := utils.SkipTLSVerify()
	savedLocal := utils.AllowLocalConnections()
	t.Cleanup(func() {
		utils.SetSkipTLSVerify(savedSkip)
		utils.SetAllowLocalConnections(savedLocal)
	})
	utils.SetAllowLocalConnections(true)
	utils.SetSkipTLSVerify(false)

	req, err := http.NewRequest(http.MethodGet, server.URL, http.NoBody)
	if err != nil {
		t.Fatalf("build request: %v", err)
	}
	if resp, err := newS3HTTPClient().Do(req); err == nil {
		_ = resp.Body.Close()
		t.Fatal("S3 client accepted an untrusted certificate with TLS_SKIP_VERIFY unset")
	}

	utils.SetSkipTLSVerify(true)
	resp, err := newS3HTTPClient().Do(req)
	if err != nil {
		t.Fatalf("S3 client rejected a self-signed endpoint with TLS_SKIP_VERIFY=true: %v", err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want %d", resp.StatusCode, http.StatusOK)
	}
}

// TestS3ProbeAgainstSelfSignedBackend proves the policy is wired end to end:
// with TLS_SKIP_VERIFY=true a reachable self-signed S3-compatible backend passes
// the startup attachment storage probe.
func TestS3ProbeAgainstSelfSignedBackend(t *testing.T) {
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	savedSkip := utils.SkipTLSVerify()
	savedLocal := utils.AllowLocalConnections()
	t.Cleanup(func() {
		utils.SetSkipTLSVerify(savedSkip)
		utils.SetAllowLocalConnections(savedLocal)
	})
	utils.SetAllowLocalConnections(true)
	utils.SetSkipTLSVerify(true)

	store, err := NewS3(S3Config{
		Endpoint:        server.URL,
		Bucket:          "attachments",
		Region:          "us-east-1",
		AccessKeyID:     "test-access-key",
		SecretAccessKey: "test-secret-key",
		ForcePathStyle:  true,
	})
	if err != nil {
		t.Fatalf("NewS3: %v", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := store.Probe(ctx); err != nil {
		t.Fatalf("Probe against a self-signed backend with TLS_SKIP_VERIFY=true: %v", err)
	}
}
