//go:build test

package v2

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestDecodeOptionalActionTemplateBody(t *testing.T) {
	// Legacy callers send no body; the binding stays zero.
	r := httptest.NewRequest(http.MethodPost, "/apply", nil)
	var input applyActionTemplateRequest
	if err := decodeOptionalJSON(r, &input); err != nil {
		t.Fatalf("empty body: %v", err)
	}
	if input.BindingID != 0 {
		t.Fatalf("empty body binding = %d, want 0", input.BindingID)
	}

	r = httptest.NewRequest(http.MethodPost, "/apply", bytes.NewBufferString(`{"binding_id":12}`))
	r.Header.Set("Content-Type", "application/json")
	if err := decodeOptionalJSON(r, &input); err != nil {
		t.Fatalf("json body: %v", err)
	}
	if input.BindingID != 12 {
		t.Fatalf("binding = %d, want 12", input.BindingID)
	}

	r = httptest.NewRequest(http.MethodPost, "/apply", bytes.NewBufferString(`{"binding_id":"x"}`))
	r.Header.Set("Content-Type", "application/json")
	if err := decodeOptionalJSON(r, &input); err == nil {
		t.Fatal("invalid binding id accepted")
	}

	// A valid object followed by whitespace past the 1 MiB limit and a second
	// value beyond it must be rejected as too large, not silently truncated.
	oversized := `{"binding_id":1}` + strings.Repeat(" ", 1<<20) + `{"binding_id":2}`
	r = httptest.NewRequest(http.MethodPost, "/apply", bytes.NewBufferString(oversized))
	r.Header.Set("Content-Type", "application/json")
	if err := decodeOptionalJSON(r, &input); err == nil {
		t.Fatal("oversized apply body accepted")
	}
}
