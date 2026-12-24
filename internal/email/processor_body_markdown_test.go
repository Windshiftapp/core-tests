//go:build test

package email_test

import (
	"context"
	"testing"

	"windshift/internal/email"
)

func TestProcessorEmailHTMLDescriptionPreservesFormatting(t *testing.T) {
	env := setupProcessorTestEnv(t, false)
	message := newTestEmail("<formatted-description@example.com>", "Printer offline", "Hello team,\n\nThe printer is offline.\n\nRestart attempted\nStill failing")
	message.HTMLBody = `<p>Hello team,</p><p>The <strong>printer is offline</strong>.</p><ul><li>Restart attempted</li><li>Still failing</li></ul>`

	result, err := env.processor.ProcessEmail(context.Background(), message, env.channelID, 0, env.config)
	if err != nil {
		t.Fatal(err)
	}
	if result.Action != email.ActionItemCreated || result.ItemID == nil {
		t.Fatalf("result = %#v, want created item", result)
	}
	var description string
	if err := env.db.QueryRow(`SELECT description FROM items WHERE id = ?`, *result.ItemID).Scan(&description); err != nil {
		t.Fatal(err)
	}
	want := "Hello team,\n\nThe **printer is offline**.\n\n- Restart attempted\n- Still failing"
	if description != want {
		t.Fatalf("description = %q, want %q", description, want)
	}
}

func TestProcessorEmailHTMLReplyPreservesFormattingAndThread(t *testing.T) {
	env := setupProcessorTestEnv(t, false)
	ctx := context.Background()
	original := newTestEmail("<formatted-thread@example.com>", "Printer offline", "Please investigate the printer.")
	created, err := env.processor.ProcessEmail(ctx, original, env.channelID, 0, env.config)
	if err != nil {
		t.Fatal(err)
	}
	if created.Action != email.ActionItemCreated || created.ItemID == nil {
		t.Fatalf("original result = %#v, want created item", created)
	}
	replyKey := email.SeedReplyKey(t, env.db, env.channelID, *created.ItemID, original.From.Address)
	reply := newTestReplyEmail("<formatted-reply@example.com>", replyKey, "Still failing after restart.")
	reply.HTMLBody = `<p>Still <strong>failing</strong> after restart.</p><blockquote><p>Previous request</p></blockquote><p>Best regards,</p><p>Customer</p>`

	result, err := env.processor.ProcessEmail(ctx, reply, env.channelID, 0, env.config)
	if err != nil {
		t.Fatal(err)
	}
	if result.Action != email.ActionCommentAdded || result.ItemID == nil || *result.ItemID != *created.ItemID || result.CommentID == nil {
		t.Fatalf("reply result = %#v, want comment on item %d", result, *created.ItemID)
	}
	var content string
	var customerID int
	if err := env.db.QueryRow(`SELECT content, portal_customer_id FROM comments WHERE id = ?`, *result.CommentID).Scan(&content, &customerID); err != nil {
		t.Fatal(err)
	}
	if want := "Still **failing** after restart."; content != want {
		t.Fatalf("comment = %q, want %q", content, want)
	}
	var creatorID int
	if err := env.db.QueryRow(`SELECT creator_portal_customer_id FROM items WHERE id = ?`, *created.ItemID).Scan(&creatorID); err != nil {
		t.Fatal(err)
	}
	if customerID != creatorID {
		t.Fatalf("reply customer = %d, want original requester %d", customerID, creatorID)
	}
}
