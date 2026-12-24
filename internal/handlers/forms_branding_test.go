//go:build test

package handlers

import (
	"testing"

	"windshift/internal/models"
)

// TestPublicFormChannelDropsUnsafeLogo pins the public response contract:
// uploaded same-origin paths and external HTTP(S) logos are served, while
// stored values that a browser would treat as executable or protocol-relative
// are dropped instead of reaching the public form.
func TestPublicFormChannelDropsUnsafeLogo(t *testing.T) {
	tests := []struct {
		name string
		logo string
		want string
	}{
		{name: "uploaded asset path", logo: "/api/portal-assets/9", want: "/api/portal-assets/9"},
		{name: "external https", logo: "https://cdn.example.com/logo.png", want: "https://cdn.example.com/logo.png"},
		{name: "protocol relative", logo: "//evil.example/logo.png", want: ""},
		{name: "executable scheme", logo: "javascript:alert(1)", want: ""},
	}

	var h FormHandler
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := &channelResult{config: models.ChannelConfig{FormLogoURL: tt.logo}}
			got := h.publicFormChannel("support", result).LogoURL
			if got != tt.want {
				t.Fatalf("LogoURL = %q, want %q", got, tt.want)
			}
		})
	}
}
