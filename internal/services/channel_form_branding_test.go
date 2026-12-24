//go:build test

package services

import (
	"testing"

	"windshift/internal/models"
)

// TestValidateGeneralChannelURLs_FormLogo pins the form branding contract:
// uploaded logos are same-origin asset paths, external logos must be plain
// HTTP(S), and executable or protocol-relative values are rejected.
func TestValidateGeneralChannelURLs_FormLogo(t *testing.T) {
	tests := []struct {
		name    string
		logoURL string
		wantErr bool
	}{
		{name: "empty", logoURL: ""},
		{name: "uploaded asset path", logoURL: "/api/portal-assets/12"},
		{name: "external https logo", logoURL: "https://cdn.example.com/logo.png"},
		{name: "protocol relative", logoURL: "//evil.example/logo.png", wantErr: true},
		{name: "executable scheme", logoURL: "javascript:alert(1)", wantErr: true},
		{name: "embedded credentials", logoURL: "https://user:pass@example.com/logo.png", wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			config := &models.ChannelConfig{FormLogoURL: tt.logoURL}
			err := validateGeneralChannelURLs(config, nil)
			if (err != nil) != tt.wantErr {
				t.Fatalf("validateGeneralChannelURLs(form_logo_url=%q) error = %v, wantErr %v", tt.logoURL, err, tt.wantErr)
			}
		})
	}
}
