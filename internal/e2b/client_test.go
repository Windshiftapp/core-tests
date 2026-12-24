//go:build test

package e2b

import (
	"errors"
	"testing"
)

// TestEnvDBBasePrefersSandboxBase pins the envd origin resolution. Self-hosted
// E2B returns no Domain and serves envd on a separate client-proxy origin, so
// an operator-supplied sandbox base must win over the control API fallback.
func TestEnvDBBasePrefersSandboxBase(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		sb   Sandbox
		want string
	}{
		{
			name: "sandbox base with scheme wins over api base",
			sb:   Sandbox{SandboxBase: "http://100.95.176.133:3002", APIBase: "http://100.95.176.133:3000"},
			want: "http://100.95.176.133:3002",
		},
		{
			name: "sandbox base without scheme defaults to https",
			sb:   Sandbox{SandboxBase: "sandbox.internal:3002"},
			want: "https://sandbox.internal:3002",
		},
		{
			name: "sandbox base trims a trailing slash",
			sb:   Sandbox{SandboxBase: "http://host:3002/"},
			want: "http://host:3002",
		},
		{
			name: "supported provider domain routes through the shared sandbox host",
			sb:   Sandbox{ID: "sbx1", Domain: "e2b.app", APIBase: "https://api.e2b.app"},
			want: "https://sandbox.e2b.app",
		},
		{
			name: "custom provider domain routes through the per-sandbox host",
			sb:   Sandbox{ID: "sbx1", Domain: "myprovider.example", APIBase: "https://api.myprovider.example"},
			want: "https://49983-sbx1.myprovider.example",
		},
		{
			name: "api.e2b.app maps to the sandbox host",
			sb:   Sandbox{APIBase: "https://api.e2b.app"},
			want: "https://sandbox.e2b.app",
		},
		{
			name: "self-hosted falls back to the api base without a sandbox base",
			sb:   Sandbox{APIBase: "http://host:3000"},
			want: "http://host:3000",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := envdBase(tt.sb); got != tt.want {
				t.Errorf("envdBase() = %q, want %q", got, tt.want)
			}
		})
	}
}

// TestRetryable pins the transient/permanent split the controller uses to
// decide whether a failed sandbox create preserves the queued run.
func TestRetryable(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		err  error
		want bool
	}{
		{name: "transport error is retryable", err: errors.New("dial tcp: connection refused"), want: true},
		{name: "503 is retryable", err: &StatusError{Code: 503}, want: true},
		{name: "500 is retryable", err: &StatusError{Code: 500}, want: true},
		{name: "429 is retryable", err: &StatusError{Code: 429}, want: true},
		{name: "408 is retryable", err: &StatusError{Code: 408}, want: true},
		{name: "400 is permanent", err: &StatusError{Code: 400}, want: false},
		{name: "404 is permanent", err: &StatusError{Code: 404}, want: false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := Retryable(tt.err); got != tt.want {
				t.Errorf("Retryable(%v) = %v, want %v", tt.err, got, tt.want)
			}
		})
	}
}
