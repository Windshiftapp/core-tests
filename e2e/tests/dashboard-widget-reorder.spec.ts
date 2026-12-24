import { authenticateAdminRequest, createWorkspaceViaAPI } from '../fixtures/api-helpers';
import type { Locator, Page } from '../fixtures/context-path';
import { expect, test } from '../fixtures/errors';
import { createWorkspaceUser } from '../fixtures/role-sessions';
import { generateWorkspace } from '../fixtures/test-data';

const headers = { 'Sec-Fetch-Site': 'same-origin' };

function layout(personal: boolean) {
  const width = personal ? 6 : 1;
  return {
    ...(personal ? { grid_columns: 12 } : {}),
    sections: [
      { id: 'first', title: 'First', display_order: 0, widget_ids: ['left', 'right'] },
      { id: 'empty', title: 'Empty', display_order: 1, widget_ids: [] },
    ],
    widgets: ['left', 'right'].map((id, position) => ({
      id, position, width, section_id: 'first',
      type: personal ? 'watched-items' : 'milestone-progress',
      config: { rowCount: position === 0 ? 5 : 10 },
    })),
  };
}

async function expectOrder(section: Locator, ids: string[]) {
  await expect.poll(() => section.getByTestId(/^widget-(left|right)$/).evaluateAll(
    cards => cards.map(card => card.getAttribute('data-widget-id')),
  )).toEqual(ids);
}

async function dragBefore(source: Locator, target: Locator) {
  const handle = source.getByTestId('widget-reorder-handle');
  await handle.dragTo(target, { targetPosition: { x: 8, y: 36 }, steps: 16 });
}

function nextSave(page: Page, path: string) {
  return page.waitForResponse(response =>
    response.request().method() === 'PUT' && response.url().endsWith(path) && response.ok(),
  );
}

test('personal edit mode reorders existing cards and saves their order', async ({ page, request }) => {
  await authenticateAdminRequest(request);
  const path = '/api/user/dashboard-layout';
  const user = await createWorkspaceUser(request, 'widget-reorder');
  try {
    await page.context().clearCookies();
    const login = await page.request.post('/api/auth/login', {
      headers,
      data: { email_or_username: user.username, password: user.password, remember_me: false },
    });
    expect(login.ok()).toBeTruthy();
    expect((await page.request.put(path, { headers, data: layout(true) })).ok()).toBeTruthy();
    await page.addInitScript(() => localStorage.setItem('windshift-dashboard-onboarding-dismissed', 'true'));
    await page.goto('/homepage');
    const first = page.getByTestId('widget-section-first');
    await expectOrder(first, ['left', 'right']);
    await expect(page.getByTestId('widget-reorder-handle')).toHaveCount(0);
    await page.getByTestId('dashboard-edit-toggle').click();
    const right = page.getByTestId('widget-right');
    const left = page.getByTestId('widget-left');
    const saved = nextSave(page, path);
    await dragBefore(right, left);
    await expectOrder(first, ['right', 'left']);
    await saved;
    await page.reload();
    await expectOrder(first, ['right', 'left']);
    await expect(right).toHaveAttribute('data-widget-width', '6');

    await page.getByTestId('dashboard-customize-toggle').click();
    const empty = page.getByTestId('widget-section-empty');
    const handle = right.getByTestId('widget-reorder-handle');
    const moved = nextSave(page, path);
    await handle.dragTo(empty, { steps: 16 });
    await expectOrder(empty, ['right']);
    await moved;
    await page.reload();
    await expectOrder(empty, ['right']);
    await page.getByTestId('dashboard-edit-toggle').click();
    const returned = nextSave(page, path);
    await handle.press('ArrowUp');
    await expectOrder(first, ['left', 'right']);
    await expect(handle).toBeFocused();
    await returned;
  } finally {
    expect((await request.delete(`/api/users/${user.id}`, { headers })).ok()).toBeTruthy();
  }
});

test('workspace customization moves a widget to an empty section and back', async ({ page, request }) => {
  await authenticateAdminRequest(request);
  const ws = await createWorkspaceViaAPI(request, generateWorkspace(`reorder-${Date.now()}`));
  const path = `/api/workspaces/${ws.id}/homepage/layout`;
  try {
    expect((await request.put(path, { headers, data: layout(false) })).ok()).toBeTruthy();
    await page.goto(`/workspaces/${ws.id}/overview`);
    const first = page.getByTestId('widget-section-first');
    const empty = page.getByTestId('widget-section-empty');
    const right = page.getByTestId('widget-right');
    await expectOrder(first, ['left', 'right']);
    await page.getByTestId('workspace-dashboard-customize').click();
    const catalogCard = page.getByTestId('widget-catalog-stats');
    await catalogCard.hover();
    await empty.scrollIntoViewIfNeeded();
    const left = page.getByTestId('widget-left');
    await left.getByTestId('widget-reorder-handle').hover();
    const moved = nextSave(page, path);
    await right.getByTestId('widget-reorder-handle').dragTo(empty, { steps: 16 });
    await expectOrder(empty, ['right']);
    await expectOrder(first, ['left']);
    await moved;
    await page.reload();
    await expectOrder(empty, ['right']);
    await expect(right).toHaveAttribute('data-widget-width', '1');
    await expect(page.getByTestId('widget-reorder-handle')).toHaveCount(0);
    await page.getByTestId('workspace-dashboard-edit-toggle').click();
    await expect(page.getByTestId('widget-resize-handle')).toHaveCount(0);
    await right.getByTestId('widget-reorder-handle').evaluate(handle => handle.scrollIntoView({ block: 'nearest' }));
    const returned = nextSave(page, path);
    await dragBefore(right, left);
    await expectOrder(first, ['right', 'left']);
    await expectOrder(empty, []);
    await returned;
    await page.reload();
    await expectOrder(first, ['right', 'left']);

    await page.getByTestId('workspace-dashboard-edit-toggle').click();
    const reordered = nextSave(page, path);
    await dragBefore(left, right);
    await expectOrder(first, ['left', 'right']);
    await reordered;
    await page.getByTestId('workspace-dashboard-customize').click();
    await empty.scrollIntoViewIfNeeded();
    const added = nextSave(page, path);
    await catalogCard.dragTo(empty, { steps: 16 });
    await expect(empty.getByTestId('widget-reorder-handle')).toHaveCount(1);
    await added;
    await page.reload();
    await expectOrder(first, ['left', 'right']);
  } finally {
    expect((await request.delete(`/api/v2/workspaces/${ws.id}`, { headers })).status()).toBe(204);
  }
});
