//go:build test

package wscli

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"windshift/internal/agentskills"
)

func TestTestCaseCommandsAuthorViaV2(t *testing.T) {
	for _, tc := range []struct {
		name                string
		args                []string
		input, method, path string
		want                map[string]any
	}{
		{"create flags", []string{"create", "--title", "Reject expired token", "--status", "draft"}, "", "POST", "/rest/api/v2/workspaces/7/test-cases", map[string]any{"title": "Reject expired token", "status": "draft"}},
		{"create stdin", []string{"create", "--file", "-", "--title", "Override"}, `{"title":"From file","steps":[{"action":"Submit","data":"synthetic","expected":"401"}]}`, "POST", "/rest/api/v2/workspaces/7/test-cases", map[string]any{"title": "Override", "steps": []any{map[string]any{"action": "Submit", "data": "synthetic", "expected": "401"}}}},
		{"edit clears arrays and folder", []string{"edit", "42", "--file", "-"}, `{"steps":[],"label_ids":[],"folder_id":null}`, "PATCH", "/rest/api/v2/workspaces/7/test-cases/42", map[string]any{"steps": []any{}, "label_ids": []any{}, "folder_id": nil}},
		{"archive reversible", []string{"edit", "42", "--status", "inactive"}, "", "PATCH", "/rest/api/v2/workspaces/7/test-cases/42", map[string]any{"status": "inactive"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var got map[string]any
			var method, path, contentType string
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				method, path, contentType = r.Method, r.URL.Path, r.Header.Get("Content-Type")
				if err := json.NewDecoder(r.Body).Decode(&got); err != nil {
					t.Error(err)
				}
				_, _ = io.WriteString(w, `{"data":{"id":42,"title":"Saved","status":"draft"}}`)
			}))
			t.Cleanup(server.Close)
			args := append([]string{"test", "case"}, tc.args...)
			args = append(args, "--workspace", "7", "--output", "json")
			var out, errOut bytes.Buffer
			code := Run(context.Background(), args, strings.NewReader(tc.input), &out, &errOut, map[string]string{"WS_URL": server.URL, "WS_TOKEN": "test-token"})
			if code != 0 {
				t.Fatalf("code %d: %s", code, &errOut)
			}
			if method != tc.method || path != tc.path || !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("request = %s %s %+v; want %s %s %+v", method, path, got, tc.method, tc.path, tc.want)
			}
			if tc.method == "PATCH" && contentType != "application/merge-patch+json" {
				t.Fatalf("patch content-type = %q", contentType)
			}
			if !strings.Contains(out.String(), `"id": 42`) {
				t.Fatalf("output = %s", &out)
			}
		})
	}
}

func TestTestCaseCommandsRejectMalformedInputsWithoutRequests(t *testing.T) {
	for _, tc := range []struct {
		args  []string
		input string
	}{
		{[]string{"edit", "0", "--title", "No"}, ""},
		{[]string{"edit", "not-an-id", "--title", "No"}, ""},
		{[]string{"create", "--file", "-"}, "null"},
		{[]string{"create", "--file", "-"}, "[]"},
		{[]string{"create", "--file", "-"}, "{"},
		{[]string{"create"}, ""},
	} {
		t.Run(strings.Join(tc.args, " ")+tc.input, func(t *testing.T) {
			requests := 0
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { requests++; http.Error(w, "unexpected", 500) }))
			t.Cleanup(server.Close)
			var out, errOut bytes.Buffer
			code := Run(context.Background(), append([]string{"test", "case"}, tc.args...), strings.NewReader(tc.input), &out, &errOut, map[string]string{"WS_URL": server.URL, "WS_TOKEN": "test-token"})
			if code != 1 || requests != 0 {
				t.Fatalf("code=%d requests=%d error=%s", code, requests, &errOut)
			}
		})
	}
}

func TestTestStandardPrintsBundledPackWithoutServer(t *testing.T) {
	for _, tc := range []struct {
		args []string
		want string
	}{
		{nil, agentskills.TestCaseStandardBody}, {[]string{"--page"}, agentskills.TestCaseStandardPage}, {[]string{"--setup"}, agentskills.TestCaseStandardSetup},
	} {
		var out, errOut bytes.Buffer
		code := Run(context.Background(), append([]string{"test", "standard"}, tc.args...), nil, &out, &errOut, nil)
		if code != 0 || out.String() != tc.want {
			t.Fatalf("code=%d error=%s output=%s", code, &errOut, &out)
		}
	}
}
