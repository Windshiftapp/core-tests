import { createItemViaAPI, createWorkspaceViaAPI } from '../fixtures/api-helpers';
import { expect, test } from '../fixtures/context-path';
import { generateWorkspace } from '../fixtures/test-data';

for (const theme of ['light', 'dark']) {
  test(`Security scope presets retain visible keyboard focus in ${theme}`, async ({ page }) => {
    await page.goto('/security');
    await page.getByTestId('security-create-token').click();
    await page.evaluate((theme) => (document.documentElement.dataset.colorMode = theme), theme);
    await page.getByTestId('token-scope-preset-agent-default').focus();
    await page.keyboard.press('Tab');
    const preset = page.getByTestId('token-scope-preset-read-only');
    await expect(preset).toBeFocused();
    await expect(preset).toHaveCSS('outline-style', 'solid');
    await expect(preset).toHaveCSS('outline-width', '2px');
    await page.keyboard.press('Enter');
    await expect(preset).toBeFocused();
    await expect(page.getByTestId('token-scope-picker')).toBeVisible();
  });
}

test('Diagnostics links remain reachable at narrow text zoom and retain native new-tab navigation', async ({
  page,
  context,
}) => {
  await page.setViewportSize({ width: 320, height: 900 });
  await page.goto('/admin/diagnostics?subtab=actions');
  await expect(page.getByTestId('diagnostics-action-logs')).toBeVisible();
  await page.evaluate(() => (document.documentElement.style.fontSize = '200%'));
  const email = page.getByTestId('diagnostics-tabs-email-intake');
  await email.focus();
  await expect(email).toBeInViewport();
  await expect(email).toHaveAttribute('href', '/admin/diagnostics?subtab=email-intake');
  const newPage = context.waitForEvent('page');
  await email.click({ button: 'middle' });
  const child = await newPage;
  try {
    await expect(child).toHaveURL(/subtab=email-intake/);
    await expect(page).toHaveURL(/subtab=actions/);
  } finally {
    await child.close();
  }
  await email.press('Enter');
  await expect(page).toHaveURL(/subtab=email-intake/);
  await expect(email).toHaveAttribute('aria-current', 'page');
});

test('Personal Tasks expands with Enter and collapses with Space without losing disclosure focus', async ({
  page,
  request,
}) => {
  const workspace = await createWorkspaceViaAPI(request, generateWorkspace('Disclosure'));
  try {
    const item = await createItemViaAPI(request, workspace.id, {
      title: 'Keyboard disclosure example',
    });
    await page.goto(`/workspaces/${workspace.id}/items/${item.id}`);
    const disclosure = page.getByTestId('personal-tasks-disclosure');
    await expect(disclosure).toHaveAttribute('aria-expanded', 'false');
    await disclosure.focus();
    await page.keyboard.press('Enter');
    await expect(disclosure).toHaveAttribute('aria-expanded', 'true');
    await expect(page.getByTestId('personal-tasks-content')).toBeVisible();
    await page.keyboard.press('Space');
    await expect(disclosure).toHaveAttribute('aria-expanded', 'false');
    await expect(page.getByTestId('personal-tasks-content')).toBeHidden();
    await expect(disclosure).toBeFocused();
  } finally {
    const response = await request.delete(`/api/v2/workspaces/${workspace.id}`, {
      headers: { 'Sec-Fetch-Site': 'same-origin' },
    });
    expect(response.ok()).toBe(true);
  }
});
