//go:build test

package money

import "testing"

func TestNormalize(t *testing.T) {
	tests := []struct {
		name    string
		code    string
		want    string
		wantErr bool
	}{
		{name: "uppercase code", code: "CHF", want: "CHF"},
		{name: "trims and uppercases", code: "  chf  ", want: "CHF"},
		{name: "unknown code", code: "XYZ", wantErr: true},
		{name: "too short", code: "US", wantErr: true},
		{name: "empty", code: "", wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := Normalize(tt.code)
			if tt.wantErr {
				if err == nil {
					t.Fatalf("Normalize(%q) = %q, want an error", tt.code, got)
				}
				return
			}
			if err != nil {
				t.Fatalf("Normalize(%q): %v", tt.code, err)
			}
			if got != tt.want {
				t.Fatalf("Normalize(%q) = %q, want %q", tt.code, got, tt.want)
			}
		})
	}
}

func TestIsValid(t *testing.T) {
	if !IsValid("usd") {
		t.Fatal("IsValid(usd) = false, want true")
	}
	if IsValid("nope") {
		t.Fatal("IsValid(nope) = true, want false")
	}
}
