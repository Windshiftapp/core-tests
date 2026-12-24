//go:build test

package server

import "testing"

func TestResolveSecurityConfigProxyTrustMode(t *testing.T) {
	tests := []struct {
		name       string
		cfg        Config
		wantErr    bool
		wantMode   string
		wantStrict bool
		wantDiag   []string
		noDiag     []string
	}{
		{
			name: "empty mode defaults to legacy and warns",
			cfg: Config{
				BaseURL:          "https://example.com",
				UseProxy:         true,
				UseProxyExplicit: true,
			},
			wantMode:   "legacy",
			wantStrict: false,
			wantDiag:   []string{"PROXY_TRUST_LEGACY"},
			noDiag:     []string{"PROXY_TRUST_STRICT"},
		},
		{
			name: "strict mode with a listed proxy",
			cfg: Config{
				BaseURL:           "https://example.com",
				UseProxy:          true,
				UseProxyExplicit:  true,
				ProxyTrustMode:    "strict",
				AdditionalProxies: "10.0.0.1",
			},
			wantMode:   "strict",
			wantStrict: true,
			wantDiag:   []string{"PROXY_TRUST_STRICT"},
			noDiag:     []string{"PROXY_TRUST_LEGACY", "PROXY_TRUST_STRICT_NO_PROXIES"},
		},
		{
			name: "strict mode without listed proxies warns",
			cfg: Config{
				BaseURL:          "https://example.com",
				UseProxy:         true,
				UseProxyExplicit: true,
				ProxyTrustMode:   "strict",
			},
			wantMode:   "strict",
			wantStrict: true,
			wantDiag:   []string{"PROXY_TRUST_STRICT", "PROXY_TRUST_STRICT_NO_PROXIES"},
			noDiag:     []string{"PROXY_TRUST_LEGACY"},
		},
		{
			name: "mode is case-insensitive",
			cfg: Config{
				BaseURL:          "https://example.com",
				UseProxy:         true,
				UseProxyExplicit: true,
				ProxyTrustMode:   "STRICT",
			},
			wantMode:   "strict",
			wantStrict: true,
		},
		{
			name: "invalid mode is an error",
			cfg: Config{
				BaseURL:        "https://example.com",
				ProxyTrustMode: "loose",
			},
			wantErr: true,
		},
		{
			name: "proxy disabled emits no trust diagnostics",
			cfg: Config{
				BaseURL:        "http://localhost:8080",
				ProxyTrustMode: "strict",
			},
			wantMode:   "strict",
			wantStrict: true,
			noDiag:     []string{"PROXY_TRUST_LEGACY", "PROXY_TRUST_STRICT", "PROXY_TRUST_STRICT_NO_PROXIES"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			resolved, err := ResolveSecurityConfig(tt.cfg)
			if tt.wantErr {
				if err == nil {
					t.Fatal("expected error, got nil")
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if resolved.ProxyTrustMode != tt.wantMode {
				t.Errorf("ProxyTrustMode = %q, want %q", resolved.ProxyTrustMode, tt.wantMode)
			}
			if resolved.StrictProxyTrust != tt.wantStrict {
				t.Errorf("StrictProxyTrust = %v, want %v", resolved.StrictProxyTrust, tt.wantStrict)
			}

			codes := make(map[string]bool)
			for _, d := range resolved.Diagnostics {
				codes[d.Code] = true
			}
			for _, code := range tt.wantDiag {
				if !codes[code] {
					t.Errorf("expected diagnostic %q not found (got %v)", code, codes)
				}
			}
			for _, code := range tt.noDiag {
				if codes[code] {
					t.Errorf("unexpected diagnostic %q found", code)
				}
			}
		})
	}
}
