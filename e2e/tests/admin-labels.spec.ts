import { randomUUID } from 'node:crypto';
import { authenticateAdminRequest } from '../fixtures/api-helpers';
import { expect, test } from '../fixtures/context-path';

test('renaming a label preserves a color saved from another tab', async ({ page, request }) => {
  await authenticateAdminRequest(request);
  const headers = { 'Sec-Fetch-Site': 'same-origin' };
  const name = `label-${randomUUID()}`;
  const created = await request.post('/api/v2/labels', {
    headers,
    data: { name, color: '#123456' },
  });
  expect(created.status()).toBe(201);
  const {
    data: { id },
  } = await created.json();
  const other = await page.context().newPage();
  try {
    await page.goto('/admin/labels');
    await page.getByTestId('label-search').fill(name);
    await page.getByTestId(`label-edit-${id}`).click();
    await other.goto('/admin/labels');
    await other.getByTestId(`label-edit-${id}`).click();
    await other.getByTestId('label-color-trigger').click();
    const swatch = other.getByTestId('label-color-color').first();
    const color = (await swatch.getAttribute('title')) ?? '';
    expect(color).toMatch(/^#[0-9a-f]{6}$/i);
    await swatch.click();
    await other.getByTestId('entity-form-confirm').click();
    await expect(other.getByTestId(`label-row-${id}`)).toContainText(color);

    await page.locator('#label-name').fill(`${name}-updated`);
    await page.getByTestId('entity-form-confirm').click();
    const row = page.getByTestId(`label-row-${id}`);
    await expect(row).toContainText(`${name}-updated`);
    await page.reload();
    await expect(row).toContainText(color);
    await expect(row).toContainText(`${name}-updated`);
  } finally {
    await other.close();
    await request.delete(`/api/v2/labels/${id}`, { headers });
  }
});
