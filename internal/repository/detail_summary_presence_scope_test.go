//go:build test

package repository

import (
	"fmt"
	"testing"

	"windshift/internal/testutils"
)

func TestDetailSummaryPresenceMatchesLinkEndpointScopes(t *testing.T) {
	tdb := testutils.CreateTestDB(t, true)
	t.Cleanup(func() { _ = tdb.Close() })
	data := tdb.SeedTestData(t)
	db := tdb.GetDatabase()

	itemID := testutils.InsertID(t, db, `
		INSERT INTO items (workspace_id, title, frac_index)
		VALUES (?, 'Scoped links', ?)
	`, data.WorkspaceID, testutils.NextTestFracIndex())
	otherWorkspaceID := testutils.InsertID(t, db, `
		INSERT INTO workspaces (name, key) VALUES ('Other scope', 'OTHER-SCOPE')
	`)
	credentialID := testutils.InsertID(t, db, `
		INSERT INTO action_credentials (name, credential_type, encrypted_secret, applies_to_all_workspaces)
		VALUES ('Scoped Zammad', 'bearer_token', 'unused', false)
	`)
	for _, stmt := range []string{
		`INSERT INTO integration_providers (id, slug, name, provider_type) VALUES ('zammad-provider', 'zammad-provider', 'Zammad', 'zammad')`,
		`INSERT INTO integration_providers (id, slug, name, provider_type) VALUES ('notion-provider', 'notion-provider', 'Notion', 'notion')`,
	} {
		if _, err := db.ExecWrite(stmt); err != nil {
			t.Fatalf("insert provider: %v", err)
		}
	}
	if _, err := db.ExecWrite(`
		INSERT INTO zammad_connections (provider_id, credential_id, base_url, default_customer)
		VALUES ('zammad-provider', ?, 'https://support.example.test', 'requester@example.test')
	`, credentialID); err != nil {
		t.Fatalf("insert zammad connection: %v", err)
	}
	if _, err := db.ExecWrite(`
		INSERT INTO item_integration_links
			(id, item_id, integration_provider_id, external_id, external_url, title, link_type, linked_by)
		VALUES ('link-zammad', ?, 'zammad-provider', 'ticket-1', 'https://support.example.test/tickets/1', 'Ticket 1', 'ticket', ?)
	`, fmt.Sprint(itemID), fmt.Sprint(data.UserID)); err != nil {
		t.Fatalf("insert zammad integration link: %v", err)
	}
	if _, err := db.ExecWrite(`
		INSERT INTO zammad_ticket_links
			(id, item_id, provider_id, item_integration_link_id, correlation_key, sync_state)
		VALUES ('ticket-link-1', ?, 'zammad-provider', 'link-zammad', 'SCOPED-1', 'linked')
	`, itemID); err != nil {
		t.Fatalf("insert zammad ticket link: %v", err)
	}
	if _, err := db.ExecWrite(`
		INSERT INTO action_credential_workspaces (credential_id, workspace_id) VALUES (?, ?)
	`, credentialID, otherWorkspaceID); err != nil {
		t.Fatalf("scope credential to other workspace: %v", err)
	}

	repo := NewItemRepository(db)
	presence, err := repo.GetDetailSummaryPresenceContext(t.Context(), data.WorkspaceID, itemID)
	if err != nil {
		t.Fatalf("GetDetailSummaryPresenceContext: %v", err)
	}
	if presence.HasZammadLinks || presence.HasIntegrationLinks {
		t.Fatalf("out-of-scope presence = zammad:%v integration:%v, want false/false",
			presence.HasZammadLinks, presence.HasIntegrationLinks)
	}

	if _, err := db.ExecWrite(`
		INSERT INTO action_credential_workspaces (credential_id, workspace_id) VALUES (?, ?)
	`, credentialID, data.WorkspaceID); err != nil {
		t.Fatalf("scope credential to item workspace: %v", err)
	}
	presence, err = repo.GetDetailSummaryPresenceContext(t.Context(), data.WorkspaceID, itemID)
	if err != nil {
		t.Fatalf("GetDetailSummaryPresenceContext in scope: %v", err)
	}
	if !presence.HasZammadLinks || presence.HasIntegrationLinks {
		t.Fatalf("in-scope presence = zammad:%v integration:%v, want true/false (Zammad is not a generic link)",
			presence.HasZammadLinks, presence.HasIntegrationLinks)
	}

	if _, err := db.ExecWrite(`
		INSERT INTO item_integration_links
			(id, item_id, integration_provider_id, external_id, external_url, title, link_type, linked_by)
		VALUES ('link-notion', ?, 'notion-provider', 'page-1', 'https://notion.example.test/page-1', 'Page 1', 'page', ?)
	`, fmt.Sprint(itemID), fmt.Sprint(data.UserID)); err != nil {
		t.Fatalf("insert generic integration link: %v", err)
	}
	presence, err = repo.GetDetailSummaryPresenceContext(t.Context(), data.WorkspaceID, itemID)
	if err != nil {
		t.Fatalf("GetDetailSummaryPresenceContext with generic link: %v", err)
	}
	if !presence.HasIntegrationLinks {
		t.Fatal("has_integration_links = false, want true for a generic provider link")
	}
}
