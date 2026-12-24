//go:build test

package handlers

import (
	"encoding/json"
	"testing"
)

func TestPortalAssetFieldValueIDs(t *testing.T) {
	tests := []struct {
		name    string
		value   any
		want    []int
		wantErr bool
	}{
		{name: "json number", value: float64(7), want: []int{7}},
		{name: "object id", value: map[string]any{"id": float64(7), "title": "Bearing"}, want: []int{7}},
		{name: "string id", value: "7", want: []int{7}},
		{name: "json.Number", value: json.Number("7"), want: []int{7}},
		{name: "array flattened", value: []any{float64(7), float64(8)}, want: []int{7, 8}},
		{name: "array of objects", value: []any{map[string]any{"id": float64(7)}, map[string]any{"id": "8"}}, want: []int{7, 8}},
		{name: "zero rejected", value: float64(0), wantErr: true},
		{name: "negative rejected", value: float64(-3), wantErr: true},
		{name: "fraction rejected", value: float64(1.5), wantErr: true},
		{name: "nil rejected", value: nil, wantErr: true},
		{name: "empty string rejected", value: "", wantErr: true},
		{name: "garbage rejected", value: "not-an-id", wantErr: true},
		{name: "empty array rejected", value: []any{}, wantErr: true},
		{name: "array with one bad entry rejected", value: []any{float64(7), "nope"}, wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := portalAssetFieldValueIDs(tt.value)
			if tt.wantErr {
				if err == nil {
					t.Fatalf("portalAssetFieldValueIDs(%#v) = %v, want an error", tt.value, got)
				}
				return
			}
			if err != nil {
				t.Fatalf("portalAssetFieldValueIDs(%#v) unexpected error: %v", tt.value, err)
			}
			if len(got) != len(tt.want) {
				t.Fatalf("portalAssetFieldValueIDs(%#v) = %v, want %v", tt.value, got, tt.want)
			}
			for i := range got {
				if got[i] != tt.want[i] {
					t.Fatalf("portalAssetFieldValueIDs(%#v) = %v, want %v", tt.value, got, tt.want)
				}
			}
		})
	}
}
