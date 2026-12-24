import { createItemViaAPI, createWorkspaceViaAPI } from '../fixtures/api-helpers';
import { expect, test } from '../fixtures/context-path';
import { generateWorkspace } from '../fixtures/test-data';

test('first editor use recovers after its lazy module fails to load', async ({ page, request }) => {
  const workspace = await createWorkspaceViaAPI(request, generateWorkspace('lazy-editor-recovery'));
  try {
    const item = await createItemViaAPI(request, workspace.id, {
      title: 'Recover lazy editor',
      description: '## Recovered heading\n\nOriginal description.',
    });
    await page.route(/\/MilkdownEditor-[^/]+\.js$/, (route) => route.abort('failed'), { times: 1 });
    await page.goto(`/workspaces/${workspace.id}/items/${item.id}`);
    await expect(page.getByTestId('milkdown-load-error').first()).toBeVisible();
    await page.getByTestId('milkdown-load-reload').first().click();
    const description = page.getByTestId('item-description-display');
    await expect(description).toContainText('Recovered heading');
    await description.click();
    await expect(page.getByTestId('item-description-editor')).toContainText(
      'Original description.'
    );
    await page.getByTestId('item-description-save').click();
    await expect(description).toContainText('Recovered heading');
    await page.reload();
    await expect(description).toContainText('Original description.');
  } finally {
    expect((await request.delete(`/api/v2/workspaces/${workspace.id}`)).status()).toBe(204);
  }
});
