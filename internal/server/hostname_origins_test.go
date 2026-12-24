//go:build test

package server

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"windshift/internal/middleware"
)

func TestHostnameOnlyDeploymentOrigins(t *testing.T) {
	for _, tt := range []struct {
		name   string
		cfg    Config
		scheme string
		origin string
	}{
		{"plain localhost", Config{AllowedHosts: "localhost", AllowInsecureHTTP: true}, "http", "http://localhost:8080"},
		{"localhost without opt in", Config{AllowedHosts: "localhost"}, "http", "http://localhost:8080"},
		{"plain LAN opt in", Config{AllowedHosts: "app.example", AllowInsecureHTTP: true}, "http", "http://app.example:8080"},
		{"direct TLS wins insecure flag", Config{AllowedHosts: "app.example", TLSCertPath: "cert.pem", TLSKeyPath: "key.pem", AllowInsecureHTTP: true}, "https", "https://app.example:8080"},
		{"proxy TLS", Config{AllowedHosts: "app.example", UseProxy: true}, "https", "https://app.example:8080"},
		{"explicit full origin", Config{AllowedHosts: "https://app.example:9443"}, "http", "https://app.example:9443"},
		{"explicit BASE_URL", Config{BaseURL: "https://app.example", AllowedHosts: "app.example"}, "https", "https://app.example:8080"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			resolved, err := ResolveSecurityConfig(tt.cfg)
			if err != nil {
				t.Fatal(err)
			}
			if resolved.Scheme != tt.scheme {
				t.Errorf("scheme = %q, want %q", resolved.Scheme, tt.scheme)
			}
			origins := buildAllowedOrigins(resolved.AllowedHosts, "8080", resolved.Scheme, resolved.UseProxy)
			validator := middleware.NewCSRFValidator(origins)
			req := httptest.NewRequest(http.MethodPost, "/api/v2/priorities", nil)
			req.Header.Set("Origin", tt.origin)
			if !validator.Allows(req) {
				t.Errorf("CSRF rejected actual origin %s", tt.origin)
			}
			preflight := httptest.NewRequest(http.MethodOptions, "/api/v2/priorities", nil)
			preflight.Header.Set("Origin", tt.origin)
			preflight.Header.Set("Access-Control-Request-Method", http.MethodPost)
			handler := createCORSMiddleware(resolved.AllowedHosts, "8080", resolved.Scheme, false, resolved.UseProxy, tt.cfg.AllowInsecureHTTP)(http.NotFoundHandler())
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, preflight)
			if rec.Code != http.StatusNoContent || rec.Header().Get("Access-Control-Allow-Origin") != tt.origin {
				t.Errorf("preflight = %d %s, headers %v", rec.Code, rec.Body.String(), rec.Header())
			}
			req.Header.Set("Origin", "https://evil.example")
			if validator.Allows(req) {
				t.Fatal("CSRF accepted foreign origin")
			}
			preflight.Header.Set("Origin", "https://evil.example")
			rec = httptest.NewRecorder()
			handler.ServeHTTP(rec, preflight)
			if rec.Code != http.StatusForbidden || rec.Header().Get("Access-Control-Allow-Origin") != "" {
				t.Fatalf("foreign preflight = %d, %v", rec.Code, rec.Header())
			}
		})
	}
}

func TestInsecureNonlocalOriginRequiresOptIn(t *testing.T) {
	handler := createCORSMiddleware("app.example", "8080", "http", false, false, false)(http.NotFoundHandler())
	req := httptest.NewRequest(http.MethodOptions, "/api/v2/priorities", nil)
	req.Header.Set("Origin", "http://app.example:8080")
	req.Header.Set("Access-Control-Request-Method", http.MethodPost)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusInternalServerError || rec.Header().Get("Access-Control-Allow-Origin") != "" {
		t.Fatalf("insecure CORS configuration accepted: %d %v", rec.Code, rec.Header())
	}
}
