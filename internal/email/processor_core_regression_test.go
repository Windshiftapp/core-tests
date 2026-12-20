package email

import (
	"context"
	"fmt"
	"path/filepath"
	"testing"
	"time"

	"windshift/internal/blobstore"
	"windshift/internal/database"
	"windshift/internal/testutils"
)

func newProcessorRegressionTestDB(t *testing.T) database.Database {
	t.Helper()
	db, err := database.NewSQLiteDB(filepath.Join(t.TempDir(), "email-processor.db"))
	if err != nil {
		t.Fatalf("NewSQLiteDB: %v", err)
	}
	if err := db.Initialize(); err != nil {
		_ = db.Close()
		t.Fatalf("Initialize: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db
}

func TestProcessEmailRejectsInvalidSenderBeforeClaim(t *testing.T) {
	processor := &Processor{}
	_, err := processor.ProcessEmail(context.Background(), &ParsedEmail{
		From: EmailAddress{Address: "not-an-address"},
	}, 1, 1, nil)
	if err == nil {
		t.Fatal("invalid sender unexpectedly reached processing")
	}
}

func TestProcessEmailRejectsMissingInputWithoutPanic(t *testing.T) {
	processor := &Processor{}
	if _, err := processor.ProcessEmail(context.Background(), nil, 1, 1, nil); err == nil {
		t.Fatal("nil email unexpectedly reached processing")
	}
	if _, err := processor.ProcessEmail(context.Background(), &ParsedEmail{
		From: EmailAddress{Address: "sender@example.com"},
	}, 1, 1, nil); err == nil {
		t.Fatal("nil channel config unexpectedly reached processing")
	}
}

func TestTrackingPreclaimRecoversOnlyStaleIncompleteClaims(t *testing.T) {
	db := newProcessorRegressionTestDB(t)
	var channelID int
	if err := db.QueryRowWrite(`
		INSERT INTO channels (name, type, direction)
		VALUES ('Inbound', 'email', 'inbound') RETURNING id
	`).Scan(&channelID); err != nil {
		t.Fatalf("insert channel: %v", err)
	}
	processor := NewProcessor(db, blobstore.Disabled())
	message := &ParsedEmail{
		MessageID: "<claim@example.com>",
		From:      EmailAddress{Address: "sender@example.com"},
		Subject:   "Claim",
	}
	ctx := context.Background()

	claim, err := processor.preclaimTracking(ctx, message, channelID, nil, message.MessageID, 0)
	if err != nil || claim != trackingClaimAcquired {
		t.Fatalf("first preclaim = (%v, %v), want (acquired, nil)", claim, err)
	}
	claim, err = processor.preclaimTracking(ctx, message, channelID, nil, message.MessageID, 0)
	if err != nil || claim != trackingClaimInProgress {
		t.Fatalf("fresh duplicate preclaim = (%v, %v), want (in progress, nil)", claim, err)
	}

	if _, err := db.ExecWrite(`
		UPDATE email_message_tracking SET processed_at = ?
		WHERE channel_id = ? AND dedup_key = ?
	`, time.Now().Add(-trackingClaimStaleAfter-time.Minute), channelID, message.MessageID); err != nil {
		t.Fatalf("age incomplete claim: %v", err)
	}
	claim, err = processor.preclaimTracking(ctx, message, channelID, nil, message.MessageID, 0)
	if err != nil || claim != trackingClaimAcquired {
		t.Fatalf("stale incomplete preclaim = (%v, %v), want (acquired, nil)", claim, err)
	}

	var workspaceID, itemID int
	if err := db.QueryRowWrite(`INSERT INTO workspaces (name, key) VALUES ('Test', 'TST') RETURNING id`).Scan(&workspaceID); err != nil {
		t.Fatalf("insert workspace: %v", err)
	}
	if err := db.QueryRowWrite(`
		INSERT INTO items (workspace_id, workspace_item_number, title, frac_index)
		VALUES (?, 1, 'Claimed item', ?) RETURNING id
	`, workspaceID, testutils.NextTestFracIndex()).Scan(&itemID); err != nil {
		t.Fatalf("insert item: %v", err)
	}
	if _, err := db.ExecWrite(`
		UPDATE email_message_tracking SET item_id = ?, processed_at = ?
		WHERE channel_id = ? AND dedup_key = ?
	`, itemID, time.Now().Add(-trackingClaimStaleAfter-time.Minute), channelID, message.MessageID); err != nil {
		t.Fatalf("complete claim: %v", err)
	}
	claim, err = processor.preclaimTracking(ctx, message, channelID, nil, message.MessageID, 0)
	if err != nil || claim != trackingClaimCompleted {
		t.Fatalf("completed preclaim = (%v, %v), want (completed, nil)", claim, err)
	}

	// Deleting the created item nulls item_id via ON DELETE SET NULL. The
	// completed_at marker must keep the row deduplicated so the email is not
	// reprocessed into a fresh item.
	if _, err := db.ExecWrite(`
		UPDATE email_message_tracking SET item_id = NULL, completed_at = CURRENT_TIMESTAMP
		WHERE channel_id = ? AND dedup_key = ?
	`, channelID, message.MessageID); err != nil {
		t.Fatalf("simulate item deletion: %v", err)
	}
	claim, err = processor.preclaimTracking(ctx, message, channelID, nil, message.MessageID, 0)
	if err != nil || claim != trackingClaimCompleted {
		t.Fatalf("preclaim after item deletion = (%v, %v), want (completed, nil)", claim, err)
	}
}

// TestSenderReplyGrantIsItemScoped pins the WI-2365 contract: a sender may
// append to an item only when that item records them as its unverified contact,
// its creator, or an active external participant. Thread history, including a
// message on another channel, is not an identity.
func TestSenderReplyGrantIsItemScoped(t *testing.T) {
	db := newProcessorRegressionTestDB(t)
	insertChannel := func(name string) int {
		t.Helper()
		var id int
		if err := db.QueryRowWrite(`
			INSERT INTO channels (name, type, direction)
			VALUES (?, 'email', 'inbound') RETURNING id
		`, name).Scan(&id); err != nil {
			t.Fatalf("insert channel: %v", err)
		}
		return id
	}
	firstChannelID := insertChannel("First mailbox")
	secondChannelID := insertChannel("Second mailbox")

	var workspaceID, itemID, otherItemID int
	if err := db.QueryRowWrite(`INSERT INTO workspaces (name, key) VALUES ('Thread', 'THR') RETURNING id`).Scan(&workspaceID); err != nil {
		t.Fatalf("insert workspace: %v", err)
	}
	if err := db.QueryRowWrite(`
		INSERT INTO items (workspace_id, workspace_item_number, title, channel_id, contact_email, frac_index)
		VALUES (?, 1, 'Thread item', ?, 'sender@example.com', ?) RETURNING id
	`, workspaceID, firstChannelID, testutils.NextTestFracIndex()).Scan(&itemID); err != nil {
		t.Fatalf("insert item: %v", err)
	}
	if err := db.QueryRowWrite(`
		INSERT INTO items (workspace_id, workspace_item_number, title, channel_id, frac_index)
		VALUES (?, 2, 'Other item', ?, ?) RETURNING id
	`, workspaceID, secondChannelID, testutils.NextTestFracIndex()).Scan(&otherItemID); err != nil {
		t.Fatalf("insert other item: %v", err)
	}
	// The sender has thread history on both items, on a channel other than the
	// first item's. History alone must not authorize either of them.
	for _, entry := range []struct {
		channelID int
		itemID    int
		messageID string
	}{
		{secondChannelID, itemID, "<other-channel@example.com>"},
		{secondChannelID, otherItemID, "<other-item@example.com>"},
	} {
		if _, err := db.ExecWrite(`
			INSERT INTO email_message_tracking
				(channel_id, message_id, dedup_key, from_email, item_id)
			VALUES (?, ?, ?, 'sender@example.com', ?)
		`, entry.channelID, entry.messageID, entry.messageID, entry.itemID); err != nil {
			t.Fatalf("insert thread history: %v", err)
		}
	}

	processor := NewProcessor(db, blobstore.Disabled())
	ctx := context.Background()
	if !processor.senderIsThreadParticipant(ctx, itemID, "SENDER@example.com") {
		t.Fatal("the item's recorded contact was not authorized")
	}
	// A grant on one item authorizes nothing on another.
	if processor.senderIsThreadParticipant(ctx, otherItemID, "sender@example.com") {
		t.Fatal("a grant on another item authorized this item")
	}
	if processor.senderIsThreadParticipant(ctx, itemID, "stranger@example.com") {
		t.Fatal("unknown sender was authorized")
	}

	// Clearing the contact closes the grant even though thread history remains.
	if _, err := db.ExecWrite(`UPDATE items SET contact_email = NULL WHERE id = ?`, itemID); err != nil {
		t.Fatalf("clear contact: %v", err)
	}
	if processor.senderIsThreadParticipant(ctx, itemID, "sender@example.com") {
		t.Fatal("thread history authorized a sender without a current grant")
	}
}

// TestSenderThreadParticipationAcceptsExternalParticipant proves WI-1136: an
// explicitly added external participant can reply by email to the item's
// thread, and only to that item.
func TestSenderThreadParticipationAcceptsExternalParticipant(t *testing.T) {
	db := newProcessorRegressionTestDB(t)
	var workspaceID, itemID, otherItemID int
	if err := db.QueryRowWrite(`INSERT INTO workspaces (name, key) VALUES ('Participants', 'PRT') RETURNING id`).Scan(&workspaceID); err != nil {
		t.Fatalf("insert workspace: %v", err)
	}
	if err := db.QueryRowWrite(`
		INSERT INTO items (workspace_id, workspace_item_number, title, frac_index)
		VALUES (?, 1, 'Participant item', ?) RETURNING id
	`, workspaceID, testutils.NextTestFracIndex()).Scan(&itemID); err != nil {
		t.Fatalf("insert item: %v", err)
	}
	if err := db.QueryRowWrite(`
		INSERT INTO items (workspace_id, workspace_item_number, title, frac_index)
		VALUES (?, 2, 'Other item', ?) RETURNING id
	`, workspaceID, testutils.NextTestFracIndex()).Scan(&otherItemID); err != nil {
		t.Fatalf("insert other item: %v", err)
	}
	var customerID int
	if err := db.QueryRowWrite(`
		INSERT INTO portal_customers (name, email, created_via)
		VALUES ('Participant', 'participant@example.com', 'agent') RETURNING id
	`).Scan(&customerID); err != nil {
		t.Fatalf("insert customer: %v", err)
	}
	if _, err := db.ExecWrite(`INSERT INTO item_participants (item_id, portal_customer_id) VALUES (?, ?)`, itemID, customerID); err != nil {
		t.Fatalf("insert participant: %v", err)
	}

	processor := NewProcessor(db, blobstore.Disabled())
	if !processor.senderIsThreadParticipant(context.Background(), itemID, "PARTICIPANT@example.com") {
		t.Fatal("external participant was not authorized to reply")
	}
	if processor.senderIsThreadParticipant(context.Background(), otherItemID, "participant@example.com") {
		t.Fatal("participant on another item authorized this item")
	}
	if processor.senderIsThreadParticipant(context.Background(), itemID, "stranger@example.com") {
		t.Fatal("unknown sender was authorized")
	}
}

// TestSenderThreadParticipationRevokedByParticipantRemoval is the WI-1715
// regression: an accepted reply, then an explicit participant removal, must not
// leave the removed sender able to reply onto the original ticket through their
// old thread history. The creator and a re-added participant keep access.
func TestSenderThreadParticipationRevokedByParticipantRemoval(t *testing.T) {
	db := newProcessorRegressionTestDB(t)
	var workspaceID int
	if err := db.QueryRowWrite(`INSERT INTO workspaces (name, key) VALUES ('Removal', 'RMV') RETURNING id`).Scan(&workspaceID); err != nil {
		t.Fatalf("insert workspace: %v", err)
	}
	var channelID int
	if err := db.QueryRowWrite(`INSERT INTO channels (name, type, direction) VALUES ('Mailbox', 'email', 'inbound') RETURNING id`).Scan(&channelID); err != nil {
		t.Fatalf("insert channel: %v", err)
	}
	var customerID int
	if err := db.QueryRowWrite(`INSERT INTO portal_customers (name, email, created_via) VALUES ('Participant', 'participant@example.com', 'agent') RETURNING id`).Scan(&customerID); err != nil {
		t.Fatalf("insert customer: %v", err)
	}
	var itemID int
	if err := db.QueryRowWrite(`
		INSERT INTO items (workspace_id, workspace_item_number, title, channel_id, frac_index)
		VALUES (?, 1, 'Removal item', ?, ?) RETURNING id
	`, workspaceID, channelID, testutils.NextTestFracIndex()).Scan(&itemID); err != nil {
		t.Fatalf("insert item: %v", err)
	}
	// The participant already replied once, so thread history would normally
	// authorize their next reply.
	if _, err := db.ExecWrite(`
		INSERT INTO email_message_tracking
			(channel_id, message_id, dedup_key, from_email, item_id, direction)
		VALUES (?, '<participant@example.com>', '<participant@example.com>', 'participant@example.com', ?, 'inbound')
	`, channelID, itemID); err != nil {
		t.Fatalf("insert participant tracking: %v", err)
	}

	addParticipant := func() {
		t.Helper()
		if _, err := db.ExecWrite(`
			INSERT INTO item_participants (item_id, portal_customer_id)
			VALUES (?, ?)
			ON CONFLICT (item_id, portal_customer_id) DO NOTHING
		`, itemID, customerID); err != nil {
			t.Fatalf("add participant: %v", err)
		}
	}
	removeParticipant := func() {
		t.Helper()
		if _, err := db.ExecWrite(`DELETE FROM item_participants WHERE item_id = ? AND portal_customer_id = ?`, itemID, customerID); err != nil {
			t.Fatalf("remove participant: %v", err)
		}
		// Mirrors the tombstone ItemParticipantService.Remove writes.
		if _, err := db.ExecWrite(`
			INSERT INTO item_history (item_id, field_name, old_value, changed_at)
			VALUES (?, 'participant_removed', ?, CURRENT_TIMESTAMP)
		`, itemID, "participant@example.com"); err != nil {
			t.Fatalf("record removal history: %v", err)
		}
	}

	ctx := context.Background()
	addParticipant()
	processor := NewProcessor(db, blobstore.Disabled())
	if !processor.senderIsThreadParticipant(ctx, itemID, "participant@example.com") {
		t.Fatal("active participant was not authorized")
	}

	removeParticipant()
	if processor.senderIsThreadParticipant(ctx, itemID, "participant@example.com") {
		t.Fatal("removed participant retained thread access")
	}

	// Re-adding restores access.
	addParticipant()
	if !processor.senderIsThreadParticipant(ctx, itemID, "participant@example.com") {
		t.Fatal("re-added participant lost access")
	}

	// The creator is not a participant; a participant removal must not affect the
	// creator's own reply access.
	var creatorCustomerID int
	if err := db.QueryRowWrite(`INSERT INTO portal_customers (name, email, created_via) VALUES ('Creator', 'creator@example.com', 'agent') RETURNING id`).Scan(&creatorCustomerID); err != nil {
		t.Fatalf("insert creator: %v", err)
	}
	if _, err := db.ExecWrite(`UPDATE items SET creator_portal_customer_id = ? WHERE id = ?`, creatorCustomerID, itemID); err != nil {
		t.Fatalf("set creator: %v", err)
	}
	if !processor.senderIsThreadParticipant(ctx, itemID, "creator@example.com") {
		t.Fatal("creator lost reply access")
	}
}

// TestFindParentItemRoutesPortalReplyAcrossChannels is the WI-1546 loop under
// the WI-2365 reply-key contract: the customer replies to a notice delivered
// from the email mailbox, quoting the recipient-bound Message-ID the outbox
// recorded for their address. The synthetic submission anchor is not a reply
// key, so quoting it (or one addressed to someone else) starts a new request.
func TestFindParentItemRoutesPortalReplyAcrossChannels(t *testing.T) {
	db := newProcessorRegressionTestDB(t)
	var workspaceID int
	if err := db.QueryRowWrite(`INSERT INTO workspaces (name, key) VALUES ('Portal loop', 'PLP') RETURNING id`).Scan(&workspaceID); err != nil {
		t.Fatalf("insert workspace: %v", err)
	}
	var portalChannelID, emailChannelID int
	if err := db.QueryRowWrite(`INSERT INTO channels (name, type, direction) VALUES ('Portal', 'portal', 'inbound') RETURNING id`).Scan(&portalChannelID); err != nil {
		t.Fatalf("insert portal channel: %v", err)
	}
	if err := db.QueryRowWrite(`INSERT INTO channels (name, type, direction) VALUES ('Mailbox', 'email', 'inbound') RETURNING id`).Scan(&emailChannelID); err != nil {
		t.Fatalf("insert email channel: %v", err)
	}
	var customerID int
	if err := db.QueryRowWrite(`INSERT INTO portal_customers (name, email) VALUES ('Customer', 'customer@example.com') RETURNING id`).Scan(&customerID); err != nil {
		t.Fatalf("insert customer: %v", err)
	}
	var itemID int
	if err := db.QueryRowWrite(`
		INSERT INTO items (workspace_id, workspace_item_number, title, channel_id, creator_portal_customer_id, frac_index)
		VALUES (?, 1, 'Portal request', ?, ?, ?) RETURNING id
	`, workspaceID, portalChannelID, customerID, testutils.NextTestFracIndex()).Scan(&itemID); err != nil {
		t.Fatalf("insert portal item: %v", err)
	}
	// The synthetic thread anchor minted at submission (slice 1).
	anchorID := fmt.Sprintf("<ws-item-%d@windshift.local>", itemID)
	if _, err := db.ExecWrite(`
		INSERT INTO email_message_tracking
			(channel_id, message_id, dedup_key, from_email, item_id, direction)
		VALUES (?, ?, ?, '', ?, 'outbound')
	`, portalChannelID, anchorID, anchorID, itemID); err != nil {
		t.Fatalf("insert anchor: %v", err)
	}

	processor := NewProcessor(db, blobstore.Disabled())
	ctx := context.Background()
	if parent := processor.findParentItem(ctx, &ParsedEmail{
		InReplyTo: anchorID,
		From:      EmailAddress{Address: "customer@example.com"},
	}); parent != nil {
		t.Fatalf("synthetic anchor authorized item %d; only an outbox reply key may", *parent)
	}

	// The notice sent from the mailbox carries a key bound to the customer.
	replyKey := SeedReplyKey(t, db, emailChannelID, itemID, "customer@example.com")
	parent := processor.findParentItem(ctx, &ParsedEmail{
		InReplyTo: replyKey,
		From:      EmailAddress{Address: "customer@example.com"},
	})
	if parent == nil || *parent != itemID {
		t.Fatalf("portal reply parent = %v, want %d", parent, itemID)
	}

	// A stranger quoting the leaked key must not land on the ticket.
	if strangerParent := processor.findParentItem(ctx, &ParsedEmail{
		InReplyTo: replyKey,
		From:      EmailAddress{Address: "stranger@example.com"},
	}); strangerParent != nil {
		t.Fatalf("stranger reply matched item %d; hijack guard failed", *strangerParent)
	}

	// The key names the customer as its recipient, so they stay authorized
	// even after the ticket's mailbox changed.
	if !processor.senderIsThreadParticipant(ctx, itemID, "customer@example.com") {
		t.Fatal("reply key recipient lost authorization after channel change")
	}
}

// TestFindParentItemAcceptsLegacyBareMessageID covers the pre-upgrade path: an
// outbound Message-ID recorded before recipient-bound keys existed still
// authorizes on a ticket that has never issued one. Issuing a key closes the
// legacy path for good, even though the old tracking row remains.
func TestFindParentItemAcceptsLegacyBareMessageID(t *testing.T) {
	db := newProcessorRegressionTestDB(t)
	var workspaceID, channelID, itemID int
	if err := db.QueryRowWrite(`INSERT INTO workspaces (name, key) VALUES ('Legacy thread', 'LTH') RETURNING id`).Scan(&workspaceID); err != nil {
		t.Fatalf("insert workspace: %v", err)
	}
	if err := db.QueryRowWrite(`INSERT INTO channels (name, type, direction) VALUES ('Legacy mailbox', 'email', 'inbound') RETURNING id`).Scan(&channelID); err != nil {
		t.Fatalf("insert channel: %v", err)
	}
	if err := db.QueryRowWrite(`
		INSERT INTO items (workspace_id, workspace_item_number, title, channel_id, contact_email, frac_index)
		VALUES (?, 1, 'Legacy thread item', ?, 'sender@example.com', ?) RETURNING id
	`, workspaceID, channelID, testutils.NextTestFracIndex()).Scan(&itemID); err != nil {
		t.Fatalf("insert item: %v", err)
	}
	// A generation-0 outbound row: no recipient, so any sender gets only the
	// grant check below.
	if _, err := db.ExecWrite(`
		INSERT INTO email_message_tracking
			(channel_id, message_id, dedup_key, from_email, item_id, direction, key_generation)
		VALUES (?, 'legacy@example.com', 'legacy@example.com', 'sender@example.com', ?, 'outbound', 0)
	`, channelID, itemID); err != nil {
		t.Fatalf("insert legacy tracking: %v", err)
	}

	processor := NewProcessor(db, blobstore.Disabled())
	ctx := context.Background()
	parent := processor.findParentItem(ctx, &ParsedEmail{
		InReplyTo: "<legacy@example.com>",
		From:      EmailAddress{Address: "sender@example.com"},
	})
	if parent == nil || *parent != itemID {
		t.Fatalf("legacy bare Message-ID parent = %v, want %d", parent, itemID)
	}
	if strangerParent := processor.findParentItem(ctx, &ParsedEmail{
		InReplyTo: "<legacy@example.com>",
		From:      EmailAddress{Address: "stranger@example.com"},
	}); strangerParent != nil {
		t.Fatalf("legacy ID authorized a sender without a grant on item %d", *strangerParent)
	}

	// Once the ticket has issued a recipient-bound key, the legacy ID is dead.
	SeedReplyKey(t, db, channelID, itemID, "sender@example.com")
	if legacyParent := processor.findParentItem(ctx, &ParsedEmail{
		InReplyTo: "<legacy@example.com>",
		From:      EmailAddress{Address: "sender@example.com"},
	}); legacyParent != nil {
		t.Fatalf("legacy ID authorized item %d after a reply key was issued", *legacyParent)
	}
}
