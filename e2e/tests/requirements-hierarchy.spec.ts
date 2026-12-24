import { authenticateAdminRequest, createWorkspaceViaAPI } from '../fixtures/api-helpers';
import { expect, test } from '../fixtures/context-path';
import { generateWorkspace } from '../fixtures/test-data';

test('opt-in preserves ordinary ancestors and reversible document identity', async ({ page, request }) => {
  await authenticateAdminRequest(request);
  const ws = await createWorkspaceViaAPI(request, generateWorkspace(`req-${Date.now()}`));
  const base = `/workspaces/${ws.id}`;
  const headers = { 'Sec-Fetch-Site': 'same-origin' };
  async function seed(path: string, data: Record<string, unknown>) {
    const res = await request.post(`/api/v2${base}/${path}`, { headers, data });
    expect(res.ok(), await res.text()).toBeTruthy();
    return (await res.json()).data;
  }
  try {
    const group = await seed('pages', { title: 'Authentication', content: '' });
    const other = await seed('pages', { title: 'Unrelated notes', content: '' });
    const lookups: string[] = [];
    page.on('request', req => {
      if (req.url().includes(`/api/v2${base}/`) && req.url().includes('/requirement')) lookups.push(req.url());
    });
    await page.goto(`${base}/pages/${group.id}`);
    await page.getByTestId('page-toolbar-kebab').click();
    await expect(page.getByTestId('page-menu-history')).toBeVisible();
    await expect(page.getByTestId('page-menu-promote-requirement')).toHaveCount(0);
    expect(lookups).toEqual([]);
    await page.goto(`${base}/nav-config`);
    const toggle = page.getByTestId('nav-config-toggle-requirements');
    const entry = page.getByTestId('workspace-nav-requirements');
    await expect(toggle).toBeVisible();
    await expect(entry).toHaveCount(0);
    await toggle.click();
    await expect(entry).toBeVisible();
    const segment = page.getByTestId('requirement-key-segment');
    await expect(segment).toHaveValue('REQ');
    const doc = await seed('requirements', {
      title: 'Login', content: 'Sign in with email', parent_id: group.id,
      requirement_type: 'use_case', status: 'approved',
    });
    await entry.click();
    await expect(page).toHaveURL(`${base}/requirements/${doc.requirement_number}`);
    const parent = page.getByTestId(`page-tree-item-${group.id}`);
    const child = page.getByTestId(`page-tree-item-${doc.page_id}`);
    await expect(parent).toContainText('Authentication');
    await expect(page.getByTestId('workspace-pages-sidebar')).toHaveCSS('width', '320px');
    await expect(child.getByTestId('page-tree-page')).toHaveText('REQ-1 Login');
    await expect(child.getByTestId('page-tree-page')).toHaveAttribute('title', `${doc.key} · Login`);
    await expect(page.getByTestId(`page-tree-item-${other.id}`)).toHaveCount(0);
    await parent.getByTestId('page-tree-chevron').click();
    await expect(child).toHaveCount(0);
    await parent.getByTestId('page-tree-chevron').click();
    await page.getByTestId('requirements-register').click();
    await expect(page.getByTestId('requirements-filters')).toBeVisible();
    await child.getByTestId('page-tree-page').click();
    await expect(page.locator('#page-title-input')).toHaveValue('Login');
    await page.getByTestId('page-toolbar-kebab').click();
    await page.getByTestId('page-menu-move').click();
    await page.locator('#page-move-picker').click();
    await page.getByTestId(`page-move-parent-option-${other.id}`).click();
    await page.getByTestId('page-move-confirm').click();
    await expect(page.getByTestId(`page-tree-item-${other.id}`)).toContainText('Unrelated notes');
    await expect(parent).toHaveCount(0);
    await expect(page).toHaveURL(`${base}/requirements/${doc.requirement_number}`);
    await page.getByTestId('page-toolbar-kebab').click();
    await page.getByTestId('page-menu-convert-requirement').click();
    await page.getByTestId('dialog-confirm').click();
    await expect(page).toHaveURL(`${base}/pages/${doc.page_id}`);
    await expect(child).toContainText('Login');
    await expect(child).not.toContainText('REQ-1');
    await page.getByTestId('page-toolbar-kebab').click();
    await page.getByTestId('page-menu-convert-requirement').click();
    await page.getByTestId('dialog-confirm').click();
    await expect(page.getByTestId('page-requirement-key')).toHaveText(doc.key);
    await page.evaluate(() => localStorage.setItem('windshift-ws-sidebar-width', '180'));
    await page.reload();
    await expect(page.getByTestId('workspace-pages-sidebar')).toHaveCSS('width', '264px');
    await expect(child.getByTestId('page-tree-page')).toHaveText('REQ-1 Login');
    await page.goto(`${base}/nav-config`);
    await segment.fill('spec');
    await expect(page.getByTestId('requirement-key-preview')).toHaveText(`${ws.key}-SPEC-1`);
    await page.getByTestId('requirement-key-save').click();
    await page.getByTestId('dialog-confirm').click();
    await expect(segment).toHaveValue('SPEC');
    await toggle.click();
    await expect(entry).toHaveCount(0);
    await page.goto(`${base}/requirements/${doc.requirement_number}`);
    await expect(page).not.toHaveURL(`${base}/requirements/${doc.requirement_number}`);
    await page.goto(`${base}/pages/${doc.page_id}`);
    await expect(page.locator('#page-title-input')).toHaveValue('Login');
    await expect(page.getByTestId('page-requirement-key')).toHaveCount(0);
    await page.goto(`${base}/nav-config`);
    await toggle.click();
    await entry.click();
    await expect(page).toHaveURL(`${base}/requirements/${doc.requirement_number}`);
    await expect(child.getByTestId('page-tree-page')).toHaveText('SPEC-1 Login');
    await expect(child.getByTestId('page-tree-page')).toHaveAttribute('title', `${ws.key}-SPEC-1 · Login`);
  } finally {
    await request.delete(`/api/v2${base}`, { headers });
  }
});

test('workspace types control creation and templates without rewriting existing documents', async ({ page, request }) => {
  await authenticateAdminRequest(request);
  const ws = await createWorkspaceViaAPI(request, generateWorkspace(`req-types-${Date.now()}`));
  const base = `/workspaces/${ws.id}`;
  const configure = page.getByTestId('requirement-types-configure');
  const name = page.getByTestId('requirement-type-name');
  const template = page.getByTestId('requirement-type-template');
  try {
    await page.goto(`${base}/nav-config`);
    await page.getByTestId('nav-config-toggle-requirements').click();
    await configure.click();
    await page.getByTestId('requirement-type-add').click();
    await name.fill('Regulatory requirement');
    await template.fill('## Applicable law\n\nDescribe the regulation.');
    await page.getByTestId('requirement-type-default').click();
    await page.getByTestId('dialog-confirm').click();
    await expect(name).toHaveCount(0);
    await page.getByTestId('workspace-nav-requirements').click();
    await page.getByTestId('requirement-create').click();
    await expect(page.getByTestId('requirement-create-editor')).toContainText('Applicable law');
    await page.getByTestId('requirement-create-title').fill('Retention');
    await page.getByTestId('requirement-create-submit').click();
    await expect(page).toHaveURL(`${base}/requirements/1`);
    await expect(page.locator('#page-title-input')).toHaveValue('Retention');
    const url = page.url();
    await page.goto(`${base}/nav-config`);
    await configure.click();
    await expect(name).toHaveValue('Regulatory requirement');
    await name.fill('Legal obligation');
    await template.fill('## New template');
    const customType = page.getByTestId(/^requirement-type-select-custom_/);
    await expect(customType).toContainText('Legal obligation');
    const typeId = (await customType.getAttribute('data-testid'))?.slice('requirement-type-select-'.length);
    expect(typeId).toBeTruthy();
    await page.getByTestId('requirement-type-select-use_case').click();
    await page.getByTestId('requirement-type-default').click();
    await customType.click();
    await page.getByTestId('requirement-type-enabled').click();
    await page.getByTestId('dialog-confirm').click();
    await expect(name).toHaveCount(0);
    await page.goto(url);
    await expect(page.getByTestId('page-canvas')).toContainText('Applicable law');
    await expect(page.getByTestId('page-requirement-type')).toHaveText('Legal obligation');
    await page.goto(`${base}/requirements/new`);
    await page.locator('#requirement-create-type').click();
    const useCase = page.getByTestId('requirement-create-type-option-use_case');
    await expect(useCase).toBeVisible();
    await expect(useCase).toHaveText('Use case');
    await expect(page.getByTestId(`requirement-create-type-option-${typeId}`)).toHaveCount(0);
    await page.goto(`${base}/tests/reports?subtab=coverage`);
    await page.getByTestId('coverage-configure').click();
    await page.locator('#coverage-source').click();
    await page.locator('#coverage-source-option-pages').click();
    const retired = page.locator(`#coverage-pages-type-${typeId}`);
    await expect(retired).toContainText('Legal obligation');
    await expect(retired).toHaveAttribute('aria-pressed', 'false');
    await retired.click();
    await page.getByTestId('coverage-save').click();
    await expect(page.getByTestId('coverage-results')).toContainText('Legal obligation');
  } finally {
    await request.delete(`/api/v2${base}`, { headers: { 'Sec-Fetch-Site': 'same-origin' } });
  }
});

test('new requirements use the page title, inline properties and full-width editor', async ({ page, request }, testInfo) => {
  const ws = await createWorkspaceViaAPI(request, generateWorkspace('req-layout'));
  const base = `/workspaces/${ws.id}`;
  try {
    await page.setViewportSize({ width: 1600, height: 900 });
    await page.goto(`${base}/nav-config`);
    await page.getByTestId('nav-config-toggle-requirements').click();
    await expect(page.getByTestId('workspace-nav-requirements')).toBeVisible();
    const response = await request.post(`/api/v2${base}/pages`, { data: { title: 'Design notes', content: '' } });
    expect(response.ok(), await response.text()).toBeTruthy();
    const parent = (await response.json()).data;
    await page.goto(`${base}/requirements/new?parent=${parent.id}`);
    const title = page.getByTestId('requirement-create-title');
    await expect(title).toBeVisible();
    await expect(title).toHaveAttribute('id', 'page-title-input');
    await expect(title).toBeFocused();
    const fields = [
      page.locator('#requirement-create-type'),
      page.locator('#requirement-create-status'),
      page.getByTestId('requirement-owner'),
      page.locator('#requirement-create-parent'),
    ];
    await expect(fields[3]).toHaveText('Design notes');
    const editor = page.getByTestId('page-editor');
    await expect(editor.getByTestId('milkdown-toolbar')).toBeVisible();
    await page.evaluate(() => document.fonts.ready);
    await page.screenshot({ path: testInfo.outputPath('requirement-editor.png') });
    const [heading, body, ...properties] = await Promise.all(
      [title, editor, ...fields].map((el) =>
        el.evaluate((node) => {
          const { top, bottom, width } = node.getBoundingClientRect();
          return { top, bottom, width, center: (top + bottom) / 2 };
        }),
      ),
    );
    expect(body.width).toBeGreaterThanOrEqual(heading.width);
    for (const field of properties) {
      expect(field.top).toBeGreaterThanOrEqual(heading.bottom);
      expect(field.bottom).toBeLessThanOrEqual(body.top);
      expect(Math.abs(field.center - properties[0].center)).toBeLessThanOrEqual(1);
    }
    await fields[3].click();
    await page.getByTestId('requirement-parent-option-root').click();
    await expect(fields[3]).toHaveText('Workspace root');
    await fields[3].click();
    await page.getByTestId('requirement-parent-search').fill('Design notes');
    await page.getByTestId(`requirement-parent-option-${parent.id}`).click();
    await expect(fields[3]).toHaveText('Design notes');
    await fields[0].click();
    await page.getByTestId('requirement-create-type-option-architecture_decision').click();
    await expect(editor).toContainText('Consequences');
    await fields[1].click();
    await page.getByTestId('requirement-create-status-option-in_review').click();
    await title.fill('Decision record');
    await title.press('Enter');
    await page.keyboard.type('Decision content');
    await expect(editor).toContainText('Decision content');
    await page.getByTestId('page-mode-read').click();
    await expect(editor.getByTestId('milkdown-toolbar')).toHaveCount(0);
    await expect(editor).toContainText('Decision content');
    await page.getByTestId('page-mode-edit').click();
    await expect(editor.getByTestId('milkdown-toolbar')).toBeVisible();
    await expect(editor).toContainText('Decision content');
    await page.getByTestId('requirement-create-submit').click();
    await expect(page).toHaveURL(`${base}/requirements/1`);
    await page.reload();
    await expect(page.getByTestId('page-requirement-type')).toHaveText('Architecture decision');
    await expect(page.getByTestId('requirement-status')).toHaveText('In review');
    await expect(editor).toContainText('Decision content');
    const rows = page.getByTestId('page-tree-page');
    await expect(rows).toHaveText(['Design notes', 'REQ-1 Decision record']);
    await page.getByTestId(`page-tree-item-${parent.id}`).getByTestId('page-tree-chevron').click();
    await expect(rows).toHaveText(['Design notes']);
  } finally {
    expect((await request.delete(`/api/v2${base}`)).status()).toBe(204);
  }
});

test('saves immediate editor input and switches coverage sources in both directions', async ({ page, request }) => {
  await authenticateAdminRequest(request);
  const ws = await createWorkspaceViaAPI(request, generateWorkspace(`req-editor-${Date.now()}`));
  const base = `/workspaces/${ws.id}`;
  try {
    await page.goto(`${base}/nav-config`);
    await page.getByTestId('nav-config-toggle-requirements').click();
    await page.getByTestId('workspace-nav-requirements').click();
    await page.getByTestId('requirement-create').click();
    await page.getByTestId('requirement-create-title').fill('Editor requirement');
    await page.getByTestId('requirement-create-editor').click();
    await page.keyboard.type('Typed in Milkdown');
    await expect(page.getByTestId('requirement-create-editor')).toContainText('Typed in Milkdown');
    await page.getByTestId('requirement-create-submit').click();
    await expect(page).toHaveURL(`${base}/requirements/1`);
    await expect(page.locator('#page-title-input')).toHaveValue('Editor requirement');
    await page.reload();
    await expect(page.getByTestId('page-canvas')).toContainText('Typed in Milkdown');
    await page.goto(`${base}/tests/reports?subtab=coverage`);
    await page.getByTestId('coverage-configure').click();
    await expect(page.getByTestId('coverage-items-type').first()).toBeVisible();
    await page.locator('#coverage-source').click();
    await page.locator('#coverage-source-option-pages').click();
    await page.getByTestId('coverage-save').click();
    await expect(page.getByTestId('coverage-results')).toContainText('Editor requirement');
    await page.getByTestId('coverage-configure').click();
    await page.locator('#coverage-source').click();
    await page.locator('#coverage-source-option-items').click();
    await page.getByTestId('coverage-items-type').first().click();
    await page.getByTestId('coverage-save').click();
    await expect(page.getByTestId('coverage-save')).toHaveCount(0);
    await page.reload();
    await page.getByTestId('coverage-configure').click();
    await expect(page.getByTestId('coverage-items-type').first()).toHaveAttribute('aria-pressed', 'true');
  } finally {
    await request.delete(`/api/v2${base}`, { headers: { 'Sec-Fetch-Site': 'same-origin' } });
  }
});
