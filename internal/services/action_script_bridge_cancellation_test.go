//go:build test

package services

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"time"
)

func TestInProcessV2DispatcherRejectsCanceledContextBeforeHandler(t *testing.T) {
	for _, expired := range []bool{false, true} {
		var ctx context.Context
		var cancel context.CancelFunc
		want := context.Canceled
		if expired {
			ctx, cancel = context.WithDeadline(context.Background(), time.Unix(1, 0))
			want = context.DeadlineExceeded
		} else {
			ctx, cancel = context.WithCancel(context.Background())
		}
		cancel()
		called := false
		dispatcher := NewInProcessV2Dispatcher(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { called = true }), 0)
		_, err := dispatcher.Dispatch(ctx, "crw_canceled", ScriptAPIRequest{Method: "POST", Path: "/items/1/comments", Body: []byte(`{"content":"must not write"}`)})
		if !errors.Is(err, want) || called {
			t.Fatalf("expired=%v: err=%v called=%v", expired, err, called)
		}
	}
}

// v2 PATCH routes decode application/merge-patch+json, so the bridge must set
// that media type instead of the generic JSON one or the handler rejects the
// request before routing.
func TestInProcessV2DispatcherSetsPatchContentType(t *testing.T) {
	cases := []struct {
		name   string
		method string
		path   string
		body   []byte
		want   string
	}{
		{name: "patch item", method: http.MethodPatch, path: "/items/7", body: []byte(`{"assignee_id":7}`), want: "application/merge-patch+json"},
		{name: "post comment", method: http.MethodPost, path: "/items/7/comments", body: []byte(`{"content":"hi","is_private":true}`), want: "application/json"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var got string
			dispatcher := NewInProcessV2Dispatcher(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
				got = r.Header.Get("Content-Type")
			}), 0)
			if _, err := dispatcher.Dispatch(context.Background(), "crw_test", ScriptAPIRequest{Method: tc.method, Path: tc.path, Body: tc.body}); err != nil {
				t.Fatalf("dispatch: %v", err)
			}
			if got != tc.want {
				t.Fatalf("content type = %q, want %q", got, tc.want)
			}
		})
	}
}
