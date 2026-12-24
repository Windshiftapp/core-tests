//go:build test

package config

import "testing"

func TestLoadHost(t *testing.T) {
	tests := []struct {
		name string
		args []string
		env  map[string]string
		want string
	}{
		{name: "omitted keeps the wildcard bind", want: ""},
		{name: "flag IPv4", args: []string{"-host=127.0.0.1"}, want: "127.0.0.1"},
		{name: "flag IPv6", args: []string{"-host=::1"}, want: "::1"},
		{name: "flag hostname", args: []string{"-host=windshift.internal"}, want: "windshift.internal"},
		{name: "environment alone", env: map[string]string{"HOST": "10.8.0.4"}, want: "10.8.0.4"},
		{name: "flag overrides environment", args: []string{"-host=127.0.0.1"}, env: map[string]string{"HOST": "10.8.0.4"}, want: "127.0.0.1"},
		{name: "explicit wildcard overrides environment", args: []string{"--host="}, env: map[string]string{"HOST": "10.8.0.4"}, want: ""},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg := loadForTest(t, tt.args, tt.env)
			if cfg.Host != tt.want {
				t.Fatalf("Host = %q, want %q", cfg.Host, tt.want)
			}
		})
	}
}

// TestLoadHostIndependentOfPublicAndSSHHosts pins the boundary: the listener
// bind address must not be derived from the public base URL or the SSH host.
func TestLoadHostIndependentOfPublicAndSSHHosts(t *testing.T) {
	cfg := loadForTest(t, []string{
		"-host=127.0.0.1",
		"-base-url=https://public.example.com",
		"-ssh-host=ssh.example.com",
	}, nil)

	if cfg.Host != "127.0.0.1" {
		t.Fatalf("Host = %q, want 127.0.0.1", cfg.Host)
	}
	if cfg.BaseURL != "https://public.example.com" {
		t.Fatalf("BaseURL = %q, want https://public.example.com", cfg.BaseURL)
	}
	if cfg.SSH.Host != "ssh.example.com" {
		t.Fatalf("SSH.Host = %q, want ssh.example.com", cfg.SSH.Host)
	}
}
