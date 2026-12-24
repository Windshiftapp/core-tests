import {
  authenticateAdminRequest,
  createItemViaAPI,
  createWorkspaceViaAPI,
  updateItemViaAPI,
} from '../fixtures/api-helpers';
import { expect, test } from '../fixtures/context-path';
import { generateItem, generateWorkspace } from '../fixtures/test-data';

test('restoring a description from history preserves the title and records a reversible edit', async ({
  page,
  request,
}) => {
  const ws = await createWorkspaceViaAPI(request, generateWorkspace(`restore${Date.now()}`));
  try {
    const original = `## Original notes\n\n${'Long description. '.repeat(10)}**Final sentence**`;
    const item = await createItemViaAPI(request, ws.id, {
      title: 'Original title',
      description: original,
    });
    await updateItemViaAPI(request, item.id, { title: 'Updated title', description: 'Replacement' });
    await page.goto(`/workspaces/${ws.id}/items/${item.id}`);
    await page.getByTestId('item-detail-history-tab').click();
    const compare = page.getByTestId('item-history-compare-description');
    await compare.click();
    await expect(page.getByTestId('item-history-previous-description')).toHaveText(original);
    await page.getByTestId('item-history-restore-description').click();
    await expect(compare).toHaveCount(2);
    await compare.first().click();
    await expect(page.getByTestId('item-history-previous-description')).toHaveText('Replacement');
    await expect(page.getByTestId('item-history-current-description')).toHaveText(original);
    await page.reload();
    await expect(page.getByTestId('item-description-display')).toContainText('Final sentence');
    await expect(page.getByTestId('item-title-edit')).toHaveText('Updated title');
  } finally {
    expect((await request.delete(`/api/v2/workspaces/${ws.id}`)).status()).toBe(204);
  }
});

test('saving an untouched Markdown editor preserves a newer description from another tab', async ({
  page,
  context,
  request,
}) => {
  const ws = await createWorkspaceViaAPI(request, generateWorkspace(`draft${Date.now()}`));
  const writer = await context.newPage();
  try {
    const item = await createItemViaAPI(request, ws.id, {
      title: 'Two open editors',
      description: '__Original formatting__',
    });
    const path = `/workspaces/${ws.id}/items/${item.id}`;
    for (const tab of [page, writer]) {
      await tab.goto(path);
      await expect(tab.getByTestId('item-detail')).toHaveAttribute('data-live-updates', 'connected');
      await tab.getByTestId('item-description-display').click();
      await expect(tab.getByTestId('item-description-editor')).toContainText('Original formatting');
    }
    await writer.getByTestId('milkdown-blockquote').click();
    await writer.getByTestId('item-description-save').click();
    const quote = (tab: typeof page) =>
      tab.getByTestId('item-description-display').evaluate((node) => {
        const block = node.querySelector('blockquote');
        return block?.checkVisibility() ? block.innerText : null;
      });
    await expect.poll(() => quote(writer)).toContain('Original formatting');

    await page.bringToFront();
    const editor = page.getByTestId('item-description-editor');
    const alert = editor.locator('#item-description-conflict');
    await expect(alert).toBeVisible();
    await expect(alert).toHaveAttribute('role', 'alert');
    expect(await editor.evaluate((node) => node.getElementsByTagName('blockquote').length)).toBe(0);
    await page.getByTestId('item-description-save').click();
    await expect.poll(() => quote(page)).toContain('Original formatting');
    await page.reload();
    await expect.poll(() => quote(page)).toContain('Original formatting');
  } finally {
    await writer.close();
    expect((await request.delete(`/api/v2/workspaces/${ws.id}`)).status()).toBe(204);
  }
});

/**
 * The item description read mode must render through the same readonly
 * Milkdown pipeline as the editor. A previous regression swapped in a
 * server-HTML pipeline whose stylesheet left headings at body size, which is
 * exactly the visual contract asserted here via computed styles.
 */
test('item description view mode styles markdown headings like the editor @critical-browser', async ({
  page,
  request,
}) => {
  await authenticateAdminRequest(request);

  const suffix = `mdview${Date.now()}w${test.info().workerIndex}`;
  const ws = await createWorkspaceViaAPI(request, generateWorkspace(suffix));
  const item = await createItemViaAPI(request, ws.id, {
    title: `Markdown view ${suffix}`,
    description: '## Styled heading\n\nPlain body paragraph with **bold** text.',
  });

  await page.goto(`/workspaces/${ws.id}/items/${item.id}`);
  const display = page.getByTestId('item-description-display');
  await expect(display).toBeVisible({ timeout: 15_000 });
  await expect(display).toContainText('Styled heading');

  const typography = await display.evaluate((node) => {
    const heading = node.querySelector('h2');
    const paragraph = node.querySelector('p');
    if (!heading || !paragraph) return null;
    const headingStyle = getComputedStyle(heading);
    const paragraphStyle = getComputedStyle(paragraph);
    return {
      headingFontSize: Number.parseFloat(headingStyle.fontSize),
      headingWeight: Number.parseInt(headingStyle.fontWeight, 10),
      paragraphFontSize: Number.parseFloat(paragraphStyle.fontSize),
      paragraphWeight: Number.parseInt(paragraphStyle.fontWeight, 10),
    };
  });
  expect(typography).not.toBeNull();
  // The regression rendered headings at body weight and size.
  expect(typography.headingWeight).toBeGreaterThanOrEqual(600);
  expect(typography.headingFontSize).toBeGreaterThan(typography.paragraphFontSize);
});

/**
 * Fenced code blocks carry their language on the <pre> as data-language in
 * Milkdown 7. The readonly highlighter used to look for a `language-*` class on
 * the <code>, so every block fell back to plain text.
 */
test('item description view mode syntax-highlights fenced code blocks', async ({
  page,
  request,
}) => {
  await authenticateAdminRequest(request);

  const suffix = `mdcode${Date.now()}w${test.info().workerIndex}`;
  const ws = await createWorkspaceViaAPI(request, generateWorkspace(suffix));
  const item = await createItemViaAPI(request, ws.id, {
    title: `Markdown code ${suffix}`,
    description: '```java\npublic static void main() {}\n```',
  });

  await page.goto(`/workspaces/${ws.id}/items/${item.id}`);
  const display = page.getByTestId('item-description-display');
  await expect(display).toBeVisible({ timeout: 15_000 });

  await expect.poll(() => display.evaluate((node) => {
    const blocks = node.querySelectorAll('pre.shiki');
    const token = blocks[0]?.querySelector('code span[style*="--shiki-light"]');
    return { count: blocks.length, code: blocks[0]?.textContent, colored: token?.checkVisibility() };
  })).toEqual({ count: 1, code: expect.stringContaining('public static void main'), colored: true });
});
