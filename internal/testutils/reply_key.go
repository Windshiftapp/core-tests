//go:build test

package testutils

import (
	"fmt"
	"strings"
	"testing"

	"windshift/internal/database"
)

// SeedReplyKey records a Windshift-issued, recipient-bound outbound Message-ID
// for itemID the way EmailReplyService does and returns the Message-ID a reply
// must reference to append to that item (WI-2365).
func SeedReplyKey(t *testing.T, db database.Database, channelID, itemID int, recipient string) string {
	t.Helper()
	if channelID <= 0 {
		t.Fatalf("seed reply key: channel id %d", channelID)
	}
	messageID := fmt.Sprintf("<ws-reply-key-item-%d-%s@windshift.test>", itemID, strings.ReplaceAll(recipient, "@", "-at-"))
	if _, err := db.ExecWrite(`
		INSERT INTO email_reply_outbox
			(kind, channel_id, item_id, to_email, subject, html_body, text_body,
			 message_id, key_generation, from_email)
		VALUES ('reply', ?, ?, ?, 'Re: test', '<p>reply</p>', 'reply', ?, 1, 'support@example.com')
	`, channelID, itemID, recipient, messageID); err != nil {
		t.Fatalf("seed reply key outbox row: %v", err)
	}
	if _, err := db.ExecWrite(`
		UPDATE items SET reply_key_issued_at = CURRENT_TIMESTAMP
		WHERE id = ? AND reply_key_issued_at IS NULL
	`, itemID); err != nil {
		t.Fatalf("mark reply key issued: %v", err)
	}
	return messageID
}
