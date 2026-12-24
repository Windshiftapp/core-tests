package jira

import "testing"

// TestPriorityMappingTarget pins which Jira priority names collapse onto the
// canonical Windshift catalog and which pass through unchanged for the importer
// to create on demand.
func TestPriorityMappingTarget(t *testing.T) {
	cases := []struct {
		name  string
		want  string
		known bool
	}{
		{"Highest", "Critical", true},
		{"blocker", "Critical", true},
		{"High", "High", true},
		{"Major", "High", true},
		{"Medium", "Medium", true},
		{"Low", "Low", true},
		{"Lowest", "Low", true},
		{"Minor", "Low", true},
		{"Trivial", "Low", true},
		{"P0", "P0", false},
		{"  Sev-1  ", "Sev-1", false},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, known := PriorityMappingTarget(tc.name)
			if got != tc.want || known != tc.known {
				t.Fatalf("PriorityMappingTarget(%q) = (%q, %t), want (%q, %t)", tc.name, got, known, tc.want, tc.known)
			}
		})
	}
}
