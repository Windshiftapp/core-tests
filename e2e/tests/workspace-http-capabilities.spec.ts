import type { Page } from '@playwright/test';
import { expect, test } from '../fixtures/context-path';
import { createGatedWorkspaceWithSessions, disposeGatedWorkspace } from '../fixtures/role-sessions';
import { chooseSelectOption, createActionViaAPI, openActionEditor, saveAction, selectNodeByType } from '../fixtures/action-editor-helpers';

async function submitAndGetId(page: Page, endpoint: RegExp): Promise<number> {
  const created = page.waitForResponse((response) =>
    response.request().method() === 'POST' && endpoint.test(new URL(response.url()).pathname)
  );
  await page.getByTestId('entity-form-confirm').click();
  const response = await created;
  expect(response.status()).toBe(201);
  const body = await response.json();
  return (body.data ?? body).id;
}

async function createCredential(page: Page, scope: string, name: string) {
  await page.getByTestId(`${scope}-credential-add`).click();
  await page.getByTestId(`${scope}-credential-name-input`).fill(name);
  await page.getByTestId(`${scope}-credential-secret-input`).fill('test-disposable-secret');
  const id = await submitAndGetId(page, /\/action-credentials$/);
  await expect(page.getByTestId(`${scope}-credential-name-${id}`)).toHaveText(name);
  return id;
}

async function createClient(page: Page, source: string, name: string, credential: string) {
  await page.getByTestId(source).click();
  await expect(page.locator('#action-capability-credential')).toContainText(credential);
  await page.locator('#cap-name').fill(name);
  await page.getByTestId('action-capability-pattern-0').fill('https://api.example.com/**');
  const id = await submitAndGetId(page, /\/(http|action)-capabilities$/);
  const row = page.getByTestId(`action-capability-row-${id}`);
  await expect(row).toContainText(name);
  await expect(row).toContainText(credential);
  await expect(row).toContainText('https://api.example.com/**');
  return id;
}

test('workspace administrator reuses a credential and selects the client in an HTTP action', async ({ request, browser }) => {
  const stamp = `wc${Date.now()}`;
  const fixture = await createGatedWorkspaceWithSessions(request, browser, stamp, [
    { label: 'manager', role: 'Administrator' },
    { label: 'editor', role: 'Editor' },
  ]);
  const { workspaceId, sessionsByLabel: { manager, editor } } = fixture;
  const { page } = manager;
  try {
    await editor.page.goto(`/workspaces/${workspaceId}/settings/action-credentials?tab=http-capabilities`);
    await expect(editor.page.getByTestId('workspace-settings-access-denied')).toBeVisible();
    await expect(editor.page.getByTestId('action-capability-add')).toHaveCount(0);
    await page.goto(`/workspaces/${workspaceId}/board`);
    await page.getByTestId('workspace-nav-settings').click();
    await page.getByTestId('workspace-admin-nav-action-credentials').click();
    const credential = `Token ${stamp}`;
    const id = await createCredential(page, 'workspace', credential);
    const source = `workspace-credential-create-client-${id}`;
    const first = `Issues ${stamp}`;
    const second = `Users ${stamp}`;
    await createClient(page, source, first, credential);
    await page.getByTestId('action-credentials-tab').click();
    const secondId = await createClient(page, source, second, credential);
    await page.reload();
    await expect(page.getByTestId(`action-capability-row-${secondId}`)).toContainText(second);
    await page.getByTestId('action-credentials-tab').click();
    const usage = page.getByTestId(`workspace-credential-usage-${id}`);
    await expect(usage).toHaveText('2');
    await usage.click();
    await expect(page.getByTestId('workspace-settings-module-action-credentials')).toContainText(`${first}, ${second}`);
    await page.getByTestId(`workspace-credential-delete-${id}`).click();
    await expect(page.getByTestId('dialog-modal')).toContainText(`${first}, ${second}`);
    await page.getByTestId('dialog-cancel').click();
    await expect(page.getByTestId('dialog-confirm')).toHaveCount(0);
    await page.getByTestId(`workspace-credential-edit-${id}`).click();
    await page.getByTestId('action-credential-enabled').click();
    await page.getByTestId('entity-form-confirm').click();
    await expect(page.getByTestId('dialog-modal')).toContainText(`${first}, ${second}`);
    await page.getByTestId('dialog-cancel').click();
    await expect(page.getByTestId('dialog-confirm')).toHaveCount(0);
    await page.getByTestId('entity-form-cancel').click();
    await expect(page.getByTestId(source)).toBeVisible();
    const action = await createActionViaAPI(request, workspaceId, {
      name: `HTTP ${stamp}`, trigger_type: 'manual',
      nodes: [
        { id: -1, node_type: 'trigger', node_config: '{}', position_x: 0, position_y: 0 },
        { id: -2, node_type: 'http_request', node_config: JSON.stringify({ method: 'GET', url_template: 'https://api.example.com/users', output_field: 'result' }), position_x: 240, position_y: 0 },
      ],
      edges: [{ source_node_id: -1, target_node_id: -2, edge_type: 'default' }],
    });
    await openActionEditor(page, workspaceId, action.id);
    await selectNodeByType(page, 'http_request');
    await chooseSelectOption(page, 'config-http-cap', secondId);
    await saveAction(page, workspaceId, action.id);
    await openActionEditor(page, workspaceId, action.id);
    await selectNodeByType(page, 'http_request');
    await expect(page.locator('#config-http-cap')).toContainText(second);
    await expect(page.getByTestId('action-manage-http-clients')).toHaveAttribute(
      'href', new RegExp(`/workspaces/${workspaceId}/settings/action-credentials\\?tab=http-capabilities$`)
    );
  } finally {
    await disposeGatedWorkspace(request, fixture);
  }
});

test('system admin uses the same credential-to-client form and can remove the client', async ({ page }) => {
  const name = `Admin ${Date.now()}`;
  await page.goto('/admin/action-capabilities?tab=credentials');
  const id = await createCredential(page, 'admin', name);
  const client = await createClient(page, `admin-credential-create-client-${id}`, `Client ${name}`, name);
  await page.getByTestId(`action-capability-delete-${client}`).click();
  await page.getByTestId('dialog-confirm').click();
  await expect(page.getByTestId(`action-capability-row-${client}`)).toHaveCount(0);
  await page.getByTestId('action-credentials-tab').click();
  await page.getByTestId(`admin-credential-delete-${id}`).click();
  await page.getByTestId('dialog-confirm').click();
  await expect(page.getByTestId(`admin-credential-name-${id}`)).toHaveCount(0);
});
