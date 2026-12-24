import { test, expect } from '../fixtures/errors';
import { createItemViaAPI, createUserViaAPI, createWorkspaceViaAPI } from '../fixtures/api-helpers';

test.beforeEach(async ({ page }) => {
  await page.route('**/api/shell-bootstrap', async (route) => {
    const response = await route.fetch();
    const body = await response.json();
    await route.fulfill({
      response,
      json: { ...body, ai: { available: true, chat_enabled: true } },
    });
  });
  await page.route('**/api/llm/connections', (route) => route.fulfill({ json: [] }));
  await page.route('**/api/ai/sessions', (route) => route.fulfill({ json: [] }));
  await page.route('**/api/ai/sessions/general', (route) => route.fulfill({ json: { id: 41 } }));
  await page.route('**/api/ai/sessions/41/messages', (route) =>
    route.fulfill({ json: [{ id: 1, role: 'user', content: 'Saved general message' }] }),
  );
  await page.route('**/api/ai/sessions/general/41/draft', (route) =>
    route.fulfill({ status: 204, body: '' }),
  );
});

test('docks beside the page and restores the saved General chat', async ({ page }) => {
  await page.setViewportSize({ width: 1440, height: 900 });
  await page.goto('/homepage');
  const main = page.getByTestId('main-content-scroll');
  const originalWidth = (await main.boundingBox())!.width;

  await page.locator('#chat-toggle-button').click();
  const input = page.getByTestId('chat-input');
  await expect(input).toBeEnabled();
  expect((await main.boundingBox())!.width).toBeLessThan(originalWidth);

  const panel = page.getByTestId('agent-chat-panel');
  const history = page.locator('#agent-chat-history');
  const toggle = page.locator('#agent-chat-history-toggle');
  await expect(panel).toContainText('Saved general message');
  await expect(history).toBeHidden();
  await toggle.click();
  await expect(toggle).toHaveAttribute('aria-expanded', 'true');
  await history.getByTestId('agent-chat-history-general').click();
  await expect(panel).toContainText('Saved general message');

  await input.press('Escape');
  await expect(toggle).toBeFocused();
  await expect(history).toBeHidden();
  await expect(panel).toContainText('Saved general message');

  await page.locator('#nav-collections').click();
  await expect(page).toHaveURL(/\/collections$/);
  await expect(panel).toBeVisible();
});

test('recovers local text when another device replaces General chat', async ({ page, allowConsoleError }) => {
  allowConsoleError(/\/api\/ai\/sessions\/general\/41\/draft.*404/);
  await page.goto('/homepage');
  await page.locator('#chat-toggle-button').click();
  const input = page.getByTestId('chat-input');
  await expect(input).toBeEnabled();
  await page.route('**/api/ai/sessions/general', (route) =>
    route.fulfill({ json: { id: 42, draft: 'Other device draft' } }),
  );
  await page.route('**/api/ai/sessions/42/messages', (route) => route.fulfill({ json: [] }));
  await page.route('**/api/ai/sessions/general/41/draft', (route) =>
    route.fulfill({ status: 404, json: { error: 'Session replaced' } }),
  );
  await input.fill('Unsaved local text');
  await expect(input).toHaveValue('Other device draft');
  await expect(page.getByTestId('chat-recovered-draft')).toHaveText('Unsaved local text');
  await expect(page.getByTestId('chat-copy-draft')).toBeEnabled();
  await page.getByTestId('chat-dismiss-draft').click();
  await expect(page.getByTestId('chat-recovered-draft')).toHaveCount(0);
  await expect(input).toHaveValue('Other device draft');
});

test('supports left docking and floating without losing the draft', async ({ page }) => {
  await page.setViewportSize({ width: 1440, height: 900 });
  await page.goto('/homepage');
  const main = page.getByTestId('main-content-scroll');
  const originalWidth = (await main.boundingBox())!.width;
  await page.locator('#chat-toggle-button').click();
  const panel = page.getByTestId('agent-chat-panel');
  const input = page.getByTestId('chat-input');
  let serverDraft = '';
  await page.route('**/api/ai/sessions/general', (route) =>
    route.fulfill({ json: { id: 41, draft: serverDraft } }),
  );
  await page.route('**/api/ai/sessions/general/41/draft', async (route) => {
    serverDraft = (route.request().postDataJSON() as { draft: string }).draft;
    await route.fulfill({ status: 204, body: '' });
  });
  await input.fill('Unsent draft');
  await expect.poll(() => serverDraft).toBe('Unsent draft');

  await page.getByTestId('agent-chat-move').click();
  const leftBounds = (await panel.boundingBox())!;
  expect(leftBounds.x + leftBounds.width).toBeLessThanOrEqual((await main.boundingBox())!.x);

  await page.getByTestId('agent-chat-float').click();
  expect((await main.boundingBox())!.width).toBe(originalWidth);
  await expect(input).toHaveValue('Unsent draft');

  await page.evaluate(() => {
    const key = 'windshift.chat-dock';
    const saved = JSON.parse(localStorage.getItem(key)!);
    localStorage.setItem(key, JSON.stringify({ ...saved, autoOpen: 'always' }));
  });
  await page.reload();
  const launcher = page.locator('#chat-toggle-button');
  await expect(launcher).toHaveAttribute('aria-expanded', 'false');
  await expect(panel).toBeHidden();
  await launcher.click();
  await expect(panel).toBeVisible();
  await expect(input).toHaveValue('Unsent draft');
  await expect(page.locator('#agent-chat-auto-open')).toHaveCount(0);
  expect((await main.boundingBox())!.width).toBe(originalWidth);

  await page.getByTestId('agent-chat-float').click();
  const redocked = (await panel.boundingBox())!;
  expect(redocked.x + redocked.width).toBeLessThanOrEqual((await main.boundingBox())!.x);
  await page.getByTestId('agent-chat-close').click();
  await expect(panel).toBeHidden();
});

test('reopens a saved agent conversation and removes it from history when archived', async ({
  page,
  request,
}) => {
  const stamp = Date.now();
  const workspace = await createWorkspaceViaAPI(request, {
    name: `Chat history ${stamp}`,
    key: `CH${stamp.toString().slice(-6)}`,
    description: 'Workspace with saved agent history',
  });
  await page.route('**/api/ai/sessions', (route) =>
    route.fulfill({
      json: [{ id: 42, title: 'Agent triage', session_type: 'standard', workspace_id: workspace.id }],
    }),
  );
  await page.route('**/api/ai/sessions/42/messages', (route) =>
    route.fulfill({ json: [{ id: 2, role: 'user', content: 'Saved agent message' }] }),
  );
  await page.route('**/api/ai/sessions/42/archive', (route) => route.fulfill({ json: {} }));

  await page.goto('/homepage');
  await page.locator('#chat-toggle-button').click();
  await page.locator('#agent-chat-history-toggle').click();
  const entry = page.getByTestId('agent-chat-history-session:42');
  await entry.click();

  const panel = page.getByTestId('agent-chat-panel');
  await expect(panel).toContainText('Saved agent message');
  await expect(entry).toHaveAttribute('aria-pressed', 'true');

  await page.getByTestId('agent-chat-archive').click();
  await expect(entry).toHaveCount(0);
  await expect(panel).toContainText('Saved general message');
});

test('retries saved history on reopen after a request fails in the same workspace', async ({
  page,
  request,
  allowConsoleError,
}) => {
  const stamp = Date.now();
  const workspace = await createWorkspaceViaAPI(request, {
    name: `Chat retry ${stamp}`,
    key: `CR${stamp.toString().slice(-6)}`,
    description: 'Workspace for the transient history error',
  });
  allowConsoleError(/\/api\/ai\/sessions.*503|Failed to load agent conversations:/);
  let requests = 0;
  await page.route('**/api/ai/sessions', async (route) => {
    if (++requests === 1) {
      await route.fulfill({ status: 503, json: { error: 'Temporarily unavailable' } });
    } else {
      await route.fulfill({
        json: [{ id: 42, title: 'Restored chat', session_type: 'standard', workspace_id: workspace.id }],
      });
    }
  });

  await page.goto(`/workspaces/${workspace.id}`);
  const launcher = page.locator('#chat-toggle-button');
  await launcher.click();
  const input = page.getByTestId('chat-input');
  await expect(input).toBeEnabled();
  expect(requests).toBe(1);

  await launcher.click();
  await expect(input).toBeHidden();
  await launcher.click();
  await page.locator('#agent-chat-history-toggle').click();
  await expect(page.getByTestId('agent-chat-history-session:42')).toHaveText('Restored chat');
  expect(requests).toBe(2);
});

test('keeps physical left and right docking in Persian', async ({ page }) => {
  await page.setViewportSize({ width: 1440, height: 900 });
  await page.route('**/api/auth/me', async (route) => {
    const response = await route.fetch();
    const body = await response.json();
    await route.fulfill({ response, json: { ...body, user: { ...body.user, language: 'fa' } } });
  });
  await page.goto('/homepage');
  await expect.poll(() => page.evaluate(() => document.documentElement.dir)).toBe('rtl');
  await page.locator('#chat-toggle-button').click();
  const panel = page.getByTestId('agent-chat-panel');
  const main = page.getByTestId('main-content-scroll');
  await expect(panel).toBeVisible();
  const mainOnLeft = (await main.boundingBox())!;
  expect((await panel.boundingBox())!.x).toBeGreaterThanOrEqual(mainOnLeft.x + mainOnLeft.width);

  await page.getByTestId('agent-chat-move').click();
  const chatOnLeft = (await panel.boundingBox())!;
  expect((await main.boundingBox())!.x).toBeGreaterThanOrEqual(chatOnLeft.x + chatOnLeft.width);
});

for (const mode of ['docked', 'floating']) {
  test(`keeps ${mode} chat behind the move-item dialog on a narrow desktop`, async ({ page, request }) => {
    const stamp = Date.now();
    const workspace = await createWorkspaceViaAPI(request, {
      name: `Chat ${mode} ${stamp}`,
      key: `${mode === 'docked' ? 'CD' : 'CF'}${stamp.toString().slice(-6)}`,
      description: 'Workspace for reviewing chat under dialogs',
    });
    const item = await createItemViaAPI(request, workspace.id, { title: 'Move this item' });
    await page.setViewportSize({ width: 900, height: 740 });
    await page.goto(`/workspaces/${workspace.id}/items/${item.id}`);
    await expect(page.getByTestId('item-detail-ready')).toBeVisible();
    await page.locator('#chat-toggle-button').click();
    await page.getByTestId(mode === 'docked' ? 'agent-chat-move' : 'agent-chat-float').click();
    const chat = page.getByTestId('agent-chat-panel');
    await expect(chat).toBeVisible();
    const chatBounds = (await chat.boundingBox())!;

    await page.getByTestId('item-detail-actions-menu').click();
    await page.getByTestId('item-move-workspace-open').click();
    const picker = page.locator('#item-move-workspace-picker');
    await expect(picker).toBeVisible();
    const bounds = (await picker.boundingBox())!;
    const overlap = {
      left: Math.max(bounds.x, chatBounds.x),
      right: Math.min(bounds.x + bounds.width, chatBounds.x + chatBounds.width),
      top: Math.max(bounds.y, chatBounds.y),
      bottom: Math.min(bounds.y + bounds.height, chatBounds.y + chatBounds.height),
    };
    expect(overlap.right).toBeGreaterThan(overlap.left);
    expect(overlap.bottom).toBeGreaterThan(overlap.top);
    // Modal isolation makes chat inert, so hit-testing alone cannot detect
    // chat painting over the dialog.
    const chatLayer = await page.locator('#agent-chat-dock').evaluate(
      (element) => Number(getComputedStyle(element).zIndex),
    );
    const dialogLayer = await picker.evaluate(
      (element) => Number(getComputedStyle(element.closest('[aria-modal="true"]')!).zIndex),
    );
    expect(chatLayer).toBeLessThan(dialogLayer);

    const point = { x: (overlap.left + overlap.right) / 2, y: (overlap.top + overlap.bottom) / 2 };
    await expect.poll(() => picker.evaluate((element, { x, y }) =>
      element.contains(document.elementFromPoint(x, y)), point)).toBe(true);
  });
}

test('moves floating chat by its header without moving the workspace', async ({ page }) => {
  await page.setViewportSize({ width: 1440, height: 900 });
  await page.goto('/homepage');
  await page.locator('#chat-toggle-button').click();
  await page.getByTestId('agent-chat-float').click();
  const panel = page.getByTestId('agent-chat-panel');
  const main = page.getByTestId('main-content-scroll');
  const start = (await panel.boundingBox())!;
  const workspace = await main.boundingBox();
  const heading = page.locator('#agent-chat-heading');
  const handle = (await heading.boundingBox())!;
  const x = handle.x + handle.width / 2;
  const y = handle.y + handle.height / 2;
  await page.mouse.move(x, y);
  await page.mouse.down();
  await page.mouse.move(x - 150, y - 110, { steps: 5 });
  await page.mouse.up();

  await expect.poll(async () => (await panel.boundingBox())?.x).toBeCloseTo(start.x - 150, 0);
  expect((await panel.boundingBox())!.y).toBeCloseTo(start.y - 110, 0);
  expect(await main.boundingBox()).toEqual(workspace);
});

test('resizes docked chat from its inner edge and remembers the width', async ({ page }) => {
  await page.setViewportSize({ width: 1440, height: 900 });
  await page.goto('/homepage');
  await page.locator('#chat-toggle-button').click();
  const panel = page.getByTestId('agent-chat-panel');
  const resize = page.getByTestId('agent-chat-resize');
  await expect(resize).toBeVisible();
  const start = (await panel.boundingBox())!.width;
  const handle = (await resize.boundingBox())!;
  const x = handle.x + handle.width / 2;
  const y = handle.y + handle.height / 2;
  await page.mouse.move(x, y);
  await page.mouse.down();
  await page.mouse.move(x - 110, y, { steps: 5 });
  await page.mouse.up();
  await expect.poll(async () => (await panel.boundingBox())?.width).toBeCloseTo(start + 110, 0);

  await page.reload();
  await page.locator('#chat-toggle-button').click();
  await expect.poll(async () => (await panel.boundingBox())?.width).toBeCloseTo(start + 110, 0);

  await resize.dblclick();
  await expect.poll(async () => (await panel.boundingBox())?.width).toBeCloseTo(start, 0);
});

test('uses an overlay when the workspace sidebar leaves no room to dock', async ({ page, request }) => {
  const stamp = Date.now();
  const workspace = await createWorkspaceViaAPI(request, {
    name: `Wide navigation ${stamp}`,
    key: `CW${stamp.toString().slice(-6)}`,
    description: 'Workspace used with fully expanded navigation',
  });
  const item = await createItemViaAPI(request, workspace.id, { title: 'Keep this item visible' });
  await page.addInitScript(() => {
    localStorage.setItem('windshift-nav-expanded', 'true');
    localStorage.setItem('windshift-ws-sidebar-width', '520');
  });
  await page.setViewportSize({ width: 1024, height: 900 });
  await page.goto(`/workspaces/${workspace.id}/items/${item.id}`);
  await expect(page.getByTestId('item-detail-ready')).toBeVisible();
  await expect(page.getByTestId('workspace-sidebar-resize')).toBeVisible();
  const main = page.getByTestId('main-content-scroll');
  const before = (await main.boundingBox())!.width;
  expect(before).toBeGreaterThan(0);

  await page.locator('#chat-toggle-button').click();
  const chat = page.getByTestId('agent-chat-panel');
  await expect(chat).toBeVisible();
  await expect.poll(async () => (await main.boundingBox())?.width).toBe(before);
  const resize = page.getByTestId('agent-chat-resize');
  await expect(resize).toHaveCount(0);

  await page.setViewportSize({ width: 1500, height: 900 });
  await expect(resize).toBeVisible();
  const itemBounds = (await main.boundingBox())!;
  expect(itemBounds.width).toBeGreaterThanOrEqual(360);
  expect((await chat.boundingBox())!.x).toBeGreaterThanOrEqual(itemBounds.x + itemBounds.width);
});

test('resizes the floating window on both axes without reflowing the workspace', async ({ page }) => {
  await page.setViewportSize({ width: 1440, height: 900 });
  await page.goto('/homepage');
  await page.locator('#chat-toggle-button').click();
  await page.getByTestId('agent-chat-float').click();
  const panel = page.getByTestId('agent-chat-panel');
  const main = page.getByTestId('main-content-scroll');
  const initial = (await panel.boundingBox())!;
  const workspace = await main.boundingBox();
  const resize = page.getByTestId('agent-chat-floating-resize');
  await expect(resize).toBeVisible();
  const handle = (await resize.boundingBox())!;
  const x = handle.x + handle.width / 2;
  const y = handle.y + handle.height / 2;
  await page.mouse.move(x, y);
  await page.mouse.down();
  await page.mouse.move(x - 140, y - 100, { steps: 5 });
  await page.mouse.up();

  await expect.poll(async () => (await panel.boundingBox())?.width).toBeCloseTo(initial.width + 140, 0);
  expect((await panel.boundingBox())!.height).toBeCloseTo(initial.height + 100, 0);
  expect(await main.boundingBox()).toEqual(workspace);
});

test('does not show the previous account transcript after signing in as a different user', async ({
  page,
  request,
  allowConsoleError,
}) => {
  const stamp = Date.now();
  const firstUser = `chat-first-${stamp}`;
  const secondUser = `chat-second-${stamp}`;
  const password = 'ChatReviewer123!';
  for (const username of [firstUser, secondUser]) {
    await createUserViaAPI(request, {
      email: `${username}@example.test`,
      username,
      password_hash: password,
      first_name: 'Chat',
      last_name: 'Reviewer',
    });
  }
  // Logout must not revoke the shared admin fixture's session in other tests.
  await page.context().clearCookies();
  allowConsoleError(/\/api\/(?:auth\/me|notifications\?limit=100&offset=0).*401/);
  async function signIn(username: string) {
    await expect(page.locator('#emailOrUsername')).toBeVisible();
    await page.locator('#emailOrUsername').fill(username);
    await page.locator('#password').fill(password);
    await page.getByTestId('login-submit').click();
  }

  await page.route('**/api/ai/chat', (route) => route.fulfill({
    json: { session_id: 41, message_id: 2, answer: 'First account private reply' },
  }));
  await page.goto('/homepage');
  await signIn(firstUser);
  const timeOrigin = await page.evaluate(() => performance.timeOrigin);
  const launcher = page.locator('#chat-toggle-button');
  const panel = page.getByTestId('agent-chat-panel');
  await launcher.click();
  await page.getByTestId('chat-input').fill('First account private question');
  await page.getByTestId('chat-send').click();
  await expect(panel).toContainText('First account private reply');

  await page.getByTestId('user-avatar-trigger').click();
  await page.getByTestId('user-avatar-sign-out').click();
  await expect(page.locator('#emailOrUsername')).toBeVisible();
  await page.route('**/api/ai/sessions/general', (route) => route.fulfill({ json: { id: 52 } }));
  await page.route('**/api/ai/sessions/52/messages', (route) =>
    route.fulfill({ json: [{ id: 3, role: 'user', content: 'Second account saved message' }] }),
  );
  await signIn(secondUser);
  await expect(launcher).toBeVisible();
  expect(await page.evaluate(() => performance.timeOrigin)).toBe(timeOrigin);

  await launcher.click();
  await expect(page.getByTestId('chat-input')).toBeEnabled();
  await expect(panel).not.toContainText('First account private');
  await page.locator('#agent-chat-history-toggle').click();
  await page.getByTestId('agent-chat-history-general').click();
  await expect(panel).toContainText('Second account saved message');
  await expect(panel).not.toContainText('First account private');
});

test('preserves item width with the terminal opened before or after chat', async ({ page, request }) => {
  const stamp = Date.now();
  const workspace = await createWorkspaceViaAPI(request, {
    name: `Chat with terminal ${stamp}`,
    key: `CT${stamp.toString().slice(-6)}`,
    description: 'Workspace for testing the terminal and chat together',
  });
  const item = await createItemViaAPI(request, workspace.id, { title: 'Keep this item readable' });
  await page.addInitScript(() => {
    localStorage.setItem('windshift-nav-expanded', 'true');
    localStorage.setItem('windshift-terminal-split', '50');
    localStorage.setItem('windshift-terminal-visible', 'true');
  });
  await page.setViewportSize({ width: 1280, height: 900 });
  await page.goto(`/workspaces/${workspace.id}/items/${item.id}`);
  await expect(page.getByTestId('item-detail-ready')).toBeVisible();

  const main = page.getByTestId('main-content-scroll');
  const launcher = page.locator('#chat-toggle-button');
  const dockResize = page.getByTestId('agent-chat-resize');
  const terminalToggle = page.locator('#global-terminal-toggle');
  await expect.poll(async () => (await main.boundingBox())?.width).toBe(412);
  await launcher.click();
  await expect(page.getByTestId('agent-chat-panel')).toBeVisible();
  await expect.poll(async () => (await main.boundingBox())?.width).toBe(412);
  await expect(dockResize).toHaveCount(0);

  await terminalToggle.press('Enter');
  await expect(dockResize).toBeVisible();
  await terminalToggle.press('Enter');
  await expect(dockResize).toHaveCount(0);
  await expect.poll(async () => (await main.boundingBox())?.width).toBe(412);
});

test('explains when a new general chat fails and lets the user retry', async ({ page, allowConsoleError }) => {
  allowConsoleError(/\/api\/ai\/sessions\/general\/41\/reset.*503/);
  let activeGeneral = 41;
  let failReset = false;
  await page.route('**/api/ai/sessions/general', (route) =>
    route.fulfill({ json: { id: activeGeneral, draft: '' } }),
  );
  await page.route('**/api/ai/sessions/41/messages', (route) =>
    route.fulfill({ json: [{ id: 1, role: 'user', content: 'Saved general message' }] }),
  );
  await page.route('**/api/ai/sessions/43/messages', (route) => route.fulfill({ json: [] }));
  await page.route('**/api/ai/sessions/general/41/reset', async (route) => {
    if (failReset) {
      failReset = false;
      await route.fulfill({ status: 503, json: { error: 'Temporarily unavailable' } });
      return;
    }
    activeGeneral = 43;
    await route.fulfill({ json: { id: 43, draft: '' } });
  });
  await page.goto('/homepage');
  await page.locator('#chat-toggle-button').click();
  const panel = page.getByTestId('agent-chat-panel');
  await expect(panel).toContainText('Saved general message');

  failReset = true;
  await page.getByTestId('agent-chat-new').click();
  const alert = page.locator('#agent-chat-new-failed');
  await expect(alert).toContainText('Your current conversation is still active.');
  await expect(panel).toContainText('Saved general message');

  await page.getByTestId('agent-chat-new-retry').click();
  await expect(alert).toBeHidden();
  await expect(panel).not.toContainText('Saved general message');
  await expect(page.getByTestId('chat-input')).toBeEnabled();
});

test('keeps sending disabled until a failed workspace fallback is retried', async ({ page, request, allowConsoleError }) => {
  const stamp = Date.now();
  const source = await createWorkspaceViaAPI(request, {
    name: `Chat fallback source ${stamp}`,
    key: `CS${stamp.toString().slice(-6)}`,
    description: 'Workspace with an active agent conversation',
  });
  const destination = await createWorkspaceViaAPI(request, {
    name: `Chat fallback destination ${stamp}`,
    key: `CF${stamp.toString().slice(-6)}`,
    description: 'Workspace where the agent conversation is unavailable',
  });
  await page.route('**/api/ai/sessions', (route) => route.fulfill({
    json: [{ id: 42, title: 'Source chat', session_type: 'standard', workspace_id: source.id }],
  }));
  await page.route('**/api/ai/sessions/42/messages', (route) =>
    route.fulfill({ json: [{ id: 2, role: 'user', content: 'Source workspace message' }] }),
  );
  allowConsoleError(/\/api\/ai\/sessions\/general.*503/);
  await page.goto(`/workspaces/${source.id}`);
  await page.locator('#chat-toggle-button').click();
  await page.locator('#agent-chat-history-toggle').click();
  await page.getByTestId('agent-chat-history-session:42').click();
  const panel = page.getByTestId('agent-chat-panel');
  await expect(panel).toContainText('Source workspace message');

  await page.route('**/api/ai/sessions/general', (route) =>
    route.fulfill({ status: 503, json: { error: 'Temporarily unavailable' } }), { times: 1 });
  await page.getByTestId('workspaces-dropdown-trigger').click();
  await page.getByTestId('workspaces-search').fill(destination.name);
  const result = page.getByTestId('workspace-dropdown-item');
  await expect(result).toHaveCount(1);
  await result.click();
  await expect(page).toHaveURL(new RegExp(`/workspaces/${destination.id}(?:/|$)`));

  const input = page.getByTestId('chat-input');
  const alert = page.locator('#agent-chat-fresh-failed');
  await expect(alert).toContainText('Retry or choose a conversation from history.');
  await expect(input).toBeDisabled();
  await expect(panel).not.toContainText('Source workspace message');

  await page.getByTestId('agent-chat-fresh-retry').click();
  await expect(alert).toBeHidden();
  await expect(input).toBeEnabled();
  await expect(panel).not.toContainText('Saved general message');
});
