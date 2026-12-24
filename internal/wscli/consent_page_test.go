//go:build test

package wscli

import (
	"strings"
	"testing"
)

// After approving in the browser the CLI redirects to its loopback page. That
// page cannot load the app stylesheet, so it has to carry the semantic token
// values itself, including a dark-mode variant — otherwise it is a stark white
// page for users in dark mode.
func TestLoopbackResultPagesFollowColorScheme(t *testing.T) {
	pages := []struct {
		name    string
		html    string
		heading string
		accent  string
	}{
		{name: "success", html: successHTML, heading: "Windshift CLI connected", accent: "--ds-status-success-text"},
		{name: "denied", html: deniedHTML, heading: "Authorization denied", accent: "--ds-status-danger-text"},
	}

	for _, page := range pages {
		t.Run(page.name, func(t *testing.T) {
			for _, want := range []string{
				`<meta name="viewport"`,
				"prefers-color-scheme: dark",
				"color-scheme: dark",
				"--ds-surface: ",
				"--ds-surface-raised: ",
				"--ds-text: ",
				"--ds-text-subtle: ",
				"--ds-border: ",
				"var(--ds-surface)",
				"var(--ds-surface-raised)",
				"var(--ds-text)",
				page.accent,
				page.heading,
			} {
				if !strings.Contains(page.html, want) {
					t.Errorf("%s page missing %q", page.name, want)
				}
			}

			// A hardcoded text color is what made the old page light-only.
			if strings.Contains(page.html, "#1f2937") {
				t.Errorf("%s page still hardcodes a light-mode text color", page.name)
			}
		})
	}
}
