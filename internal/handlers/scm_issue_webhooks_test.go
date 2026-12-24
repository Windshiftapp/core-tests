//go:build test

package handlers

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"testing"

	"windshift/internal/scm"
)

func signBody(secret string, body []byte) string {
	mac := hmac.New(sha256.New, []byte(secret))
	_, _ = mac.Write(body)
	return hex.EncodeToString(mac.Sum(nil))
}

func TestManagedWebhookProvider(t *testing.T) {
	cases := map[string]bool{
		"github": true,
		"gitea":  true,
		"gitlab": false,
	}
	for provider, want := range cases {
		if got := managedWebhookProvider(provider); got != want {
			t.Fatalf("managedWebhookProvider(%q) = %v, want %v", provider, got, want)
		}
	}
}

func TestWebhookPathForProvider(t *testing.T) {
	if got := webhookPathForProvider("gitea"); got != "gitea" {
		t.Fatalf("gitea path = %q", got)
	}
	if got := webhookPathForProvider("github"); got != "github" {
		t.Fatalf("github path = %q", got)
	}
	if got := webhookPathForProvider("gitlab"); got != "gitlab" {
		t.Fatalf("gitlab path = %q", got)
	}
}

func TestMergeWebhookEvents_PreservesUnmanagedSubscriptions(t *testing.T) {
	got := mergeWebhookEvents(
		[]string{"push", "issues", "issue_comment"},
		[]string{"issues", "workflow_job", "", "release"},
	)
	// release is managed by Windshift but no longer desired, so it is dropped;
	// workflow_job belongs to the admin and survives.
	want := []string{"push", "issues", "issue_comment", "workflow_job"}
	if len(got) != len(want) {
		t.Fatalf("merged = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("merged = %v, want %v", got, want)
		}
	}
}

func TestMergeWebhookEvents_DisablingSyncUnsubscribesIssueEvents(t *testing.T) {
	got := mergeWebhookEvents(
		[]string{"push", "pull_request", "release"},
		[]string{"push", "pull_request", "release", "issues", "issue_comment", "workflow_job"},
	)
	for _, event := range got {
		if event == "issues" || event == "issue_comment" {
			t.Fatalf("disabled sync still subscribed to %q: %v", event, got)
		}
	}
	if got[len(got)-1] != "workflow_job" {
		t.Fatalf("unmanaged subscription lost: %v", got)
	}
}

type fakeWebhookGetter struct {
	events []string
	err    error
}

func (f fakeWebhookGetter) GetWebhook(context.Context, string, string, string) (*scm.WebhookRegistration, error) {
	if f.err != nil {
		return nil, f.err
	}
	return &scm.WebhookRegistration{Events: f.events}, nil
}

// TestMergedWebhookEvents_PreservesAdminSubscriptionsOnReplacement covers a
// Forgejo rotation that registers a new hook: the outgoing hook's admin-added
// events must survive, while the provider's expanded issue events are dropped
// when issue sync is no longer desired.
func TestMergedWebhookEvents_PreservesAdminSubscriptionsOnReplacement(t *testing.T) {
	existing := []string{
		"push", "pull_request", "release",
		"issues", "issue_comment", "issue_assign", "issue_label", "issue_milestone",
		"wiki",
	}
	desired := []string{"push", "pull_request", "release"}
	merged, err := mergedWebhookEvents(context.Background(), fakeWebhookGetter{events: existing}, "acme", "widget", "77", desired)
	if err != nil {
		t.Fatalf("mergedWebhookEvents: %v", err)
	}
	got := make(map[string]bool, len(merged))
	for _, event := range merged {
		got[event] = true
	}
	if !got["wiki"] {
		t.Fatalf("admin subscription lost during replacement: %v", merged)
	}
	for _, managed := range []string{"issues", "issue_comment", "issue_assign", "issue_label", "issue_milestone"} {
		if got[managed] {
			t.Fatalf("managed event %q survived after issue sync was disabled: %v", managed, merged)
		}
	}
}

func TestMergedWebhookEvents_MissingRemoteHookKeepsDesired(t *testing.T) {
	desired := []string{"push", "issues"}
	merged, err := mergedWebhookEvents(context.Background(), fakeWebhookGetter{err: scm.ErrNotFound}, "acme", "widget", "77", desired)
	if err != nil {
		t.Fatalf("mergedWebhookEvents: %v", err)
	}
	if len(merged) != len(desired) {
		t.Fatalf("merged = %v, want the desired set", merged)
	}
}

func TestMergedWebhookEvents_PropagatesReadFailure(t *testing.T) {
	boom := errors.New("forbidden")
	if _, err := mergedWebhookEvents(context.Background(), fakeWebhookGetter{err: boom}, "acme", "widget", "77", []string{"push"}); !errors.Is(err, boom) {
		t.Fatalf("err = %v, want the read failure", err)
	}
}

func TestValidForgeSignature_AcceptsGitHubAndForgejoFormats(t *testing.T) {
	body := []byte(`{"action":"edited"}`)
	secret := "s3cret"
	digest := signBody(secret, body)

	cases := []struct {
		name      string
		signature string
		want      bool
	}{
		{"github prefix", "sha256=" + digest, true},
		{"forgejo bare hex", digest, true},
		{"uppercase hex", signBody(secret, body), true},
		{"wrong secret", signBody("other", body), false},
		{"missing", "", false},
		{"not hex", "sha256=zzzz", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := validForgeSignature(tc.signature, body, secret); got != tc.want {
				t.Fatalf("validForgeSignature(%q) = %v, want %v", tc.signature, got, tc.want)
			}
		})
	}
}

func TestValidForgeSignature_RawBodyMatters(t *testing.T) {
	secret := "s3cret"
	body := []byte(`{"action":"edited"}`)
	if validForgeSignature(signBody(secret, body), []byte(`{"action":"edited"} `), secret) {
		t.Fatal("signature matched a different body")
	}
}

func TestIgnoreIssueAction(t *testing.T) {
	for _, action := range []string{"deleted", "delete", "transferred", "unpinned", " Deleted "} {
		if !ignoreIssueAction(action) {
			t.Fatalf("action %q should be ignored", action)
		}
	}
	for _, action := range []string{"opened", "edited", "closed", "reopened", "labeled", "created"} {
		if ignoreIssueAction(action) {
			t.Fatalf("action %q should be reconciled", action)
		}
	}
}

func TestIsIssueWebhookEvent(t *testing.T) {
	for _, event := range []string{"issues", "issue_comment"} {
		if !isIssueWebhookEvent(event) {
			t.Fatalf("event %q should be an issue event", event)
		}
	}
	for _, event := range []string{"push", "pull_request", "release", "ping"} {
		if isIssueWebhookEvent(event) {
			t.Fatalf("event %q must stay on the repository-sync path", event)
		}
	}
}

func TestForgeWebhookPayload_IssueNumber(t *testing.T) {
	var commentPayload forgeWebhookPayload
	if err := json.Unmarshal([]byte(`{"action":"created","issue":{"number":42},"comment":{"id":9}}`), &commentPayload); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if got := commentPayload.issueNumber(); got != 42 {
		t.Fatalf("issue_comment number = %d, want 42", got)
	}
	if got := commentPayload.commentID(); got != 9 {
		t.Fatalf("comment id = %d, want 9", got)
	}

	var issuePayload forgeWebhookPayload
	if err := json.Unmarshal([]byte(`{"action":"edited","number":7,"issue":{"number":7}}`), &issuePayload); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if got := issuePayload.issueNumber(); got != 7 {
		t.Fatalf("issues number = %d, want 7", got)
	}
}

func TestProviderCallbackURL(t *testing.T) {
	handler := &SCMItemLinksHandler{}
	got := handler.providerCallbackURL("gitea", "key123", "https://windshift.example.com/")
	want := "https://windshift.example.com/api/scm/webhooks/gitea/key123"
	if got != want {
		t.Fatalf("callback URL = %q, want %q", got, want)
	}
}
