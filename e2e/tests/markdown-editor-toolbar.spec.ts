import type { APIRequestContext, Locator, Page } from '@playwright/test';
import { createItemViaAPI, createWorkspaceViaAPI } from '../fixtures/api-helpers';
import { expect, test } from '../fixtures/context-path';
import { generateWorkspace } from '../fixtures/test-data';

/**
 * The Markdown editor toolbar exposes the formatting commands the commonmark
 * and GFM presets already provide: headings, quote, code block, divider, links,
 * and table editing. These specs drive the toolbar buttons and assert the
 * ProseMirror document, which is what a wiki author actually sees.
 */
async function openDescriptionEditor(
	page: Page,
	request: APIRequestContext,
	suffix: string
) {
	const ws = await createWorkspaceViaAPI(request, generateWorkspace(suffix));
	const item = await createItemViaAPI(request, ws.id, {
		title: `Markdown toolbar ${suffix}`,
		description: 'Intro paragraph.',
	});

	await page.goto(`/workspaces/${ws.id}/items/${item.id}`);
	const display = page.getByTestId('item-description-display');
	await expect(display).toBeVisible({ timeout: 15_000 });
	await display.click();

	const editor = page.getByTestId('item-description-editor');
	await expect(editor).toBeVisible({ timeout: 15_000 });
	const prose = editor.getByTestId('milkdown-content');
	await expect(prose).toBeVisible({ timeout: 15_000 });
	return { ws, editor, prose };
}

function blocks(prose: Locator, tag: keyof HTMLElementTagNameMap) {
	return expect.poll(() => prose.evaluate((root, name) =>
		Array.from(root.getElementsByTagName(name), (block) => block.textContent), tag));
}

function readTables(prose: Locator) {
	return prose.evaluate((root) => {
		// Milkdown also mounts an empty table for the drag preview.
		return Array.from(root.getElementsByTagName('table'))
			.filter((table) => table.rows.length > 0)
			.map((table) => ({
				rows: table.rows.length,
				headers: table.getElementsByTagName('th').length,
				firstCell: table.rows[1]?.cells[0]?.getBoundingClientRect().toJSON(),
				lastCell: table.rows[table.rows.length - 1].cells[0]?.getBoundingClientRect().toJSON(),
			}));
	});
}

async function expectTable(prose: Locator, rows: number, headers: number) {
	await expect.poll(() => readTables(prose)).toMatchObject([{ rows, headers }]);
	return (await readTables(prose))[0];
}

async function useTableHandle(page: Page, handle: Locator) {
	const state = () => handle.evaluate((icon) => {
		const line = icon.closest('[data-show]');
		return line && { shown: line.getAttribute('data-show'), opacity: getComputedStyle(line).opacity };
	});
	await expect.poll(state).toMatchObject({ shown: 'true' });
	await handle.hover();
	await page.clock.runFor(350);
	await expect.poll(state).toMatchObject({ opacity: '1' });
	await handle.click();
}

test('markdown editor toolbar formats headings, quotes, code blocks, dividers, and links', async ({
	page,
	request,
}, testInfo) => {
	test.setTimeout(90_000);
	const suffix = `mdtoolbar${Date.now()}w${testInfo.workerIndex}`;
	const { ws, editor, prose } = await openDescriptionEditor(page, request, suffix);
	try {
		await prose.click();
		await page.keyboard.press('ControlOrMeta+a');
		await page.keyboard.type('Release notes');

		// Heading 2 via the text-style menu.
		await editor.getByTestId('milkdown-heading-menu').click();
		await page.getByTestId('milkdown-heading-2').click();
		await blocks(prose, 'h2').toEqual(['Release notes']);

		// The active heading toggles back to normal text.
		await editor.getByTestId('milkdown-heading-menu').click();
		await page.getByTestId('milkdown-heading-normal').click();
		await blocks(prose, 'h2').toEqual([]);
		await blocks(prose, 'p').toEqual(['Release notes']);

		// Quote block toggles on and off.
		await editor.getByTestId('milkdown-blockquote').click();
		await blocks(prose, 'blockquote').toEqual(['Release notes']);
		await editor.getByTestId('milkdown-blockquote').click();
		await blocks(prose, 'blockquote').toEqual([]);

		// Code block toggles on and off.
		await editor.getByTestId('milkdown-code-block').click();
		await blocks(prose, 'pre').toEqual([expect.stringContaining('Release notes')]);
		await editor.getByTestId('milkdown-code-block').click();
		await blocks(prose, 'pre').toEqual([]);

		// Link wraps the selected text and can be edited and removed.
		await prose.click();
		await page.keyboard.press('ControlOrMeta+a');
		await editor.getByTestId('milkdown-link').click();
		const linkInput = page.getByTestId('milkdown-link-input');
		await expect(linkInput).toBeVisible();
		await linkInput.fill('https://example.com/docs');
		await page.getByTestId('milkdown-link-apply').click();
		await expect.poll(() => prose.evaluate((root) =>
			Array.from(root.getElementsByTagName('a'), (link) => [link.href, link.textContent])
		)).toEqual([['https://example.com/docs', 'Release notes']]);

		// Reopening the popover on the link offers the current URL and removal.
		await editor.getByTestId('milkdown-link').click();
		await expect(page.getByTestId('milkdown-link-input')).toHaveValue('https://example.com/docs');
		await page.getByTestId('milkdown-link-remove').click();
		await blocks(prose, 'a').toEqual([]);
		await blocks(prose, 'p').toHaveProperty('0', 'Release notes');

		// Divider inserts a horizontal rule after the paragraph.
		await prose.press('ControlOrMeta+a');
		await prose.press('ArrowRight');
		await editor.getByTestId('milkdown-divider').click();
		await blocks(prose, 'hr').toHaveLength(1);
		await blocks(prose, 'p').toHaveProperty('0', 'Release notes');

		// Saving persists the document.
		await page.getByTestId('item-description-save').click();
		const display = page.getByTestId('item-description-display');
		await expect(display).toBeVisible({ timeout: 15_000 });
		await blocks(display, 'hr').toHaveLength(1);
		await blocks(display, 'p').toHaveProperty('0', 'Release notes');
	} finally {
		expect((await request.delete(`/api/v2/workspaces/${ws.id}`)).status()).toBe(204);
	}
});

test('markdown editor table controls add rows and columns on hover', async ({ page, request }, testInfo) => {
	test.setTimeout(90_000);
	const suffix = `mdtable${Date.now()}w${testInfo.workerIndex}`;
	await page.clock.install();
	const { ws, editor, prose } = await openDescriptionEditor(page, request, suffix);
	try {
		await prose.click();
		await editor.getByTestId('milkdown-table-menu').click();
		await page.getByTestId('milkdown-insert-table').click();

		const { firstCell: cellBox } = await expectTable(prose, 3, 3);

		// Hovering a cell's right edge reveals the add-column control.
		await page.mouse.move(cellBox.x + cellBox.width - 3, cellBox.y + cellBox.height / 2, { steps: 4 });
		await useTableHandle(page, prose.getByTestId('milkdown-table-add-column'));
		const { lastCell: lastBox } = await expectTable(prose, 3, 4);

		// Hovering a body row's bottom edge reveals the add-row control.
		await page.mouse.move(lastBox.x + lastBox.width / 2, lastBox.y + lastBox.height - 3, { steps: 4 });
		await useTableHandle(page, prose.getByTestId('milkdown-table-add-row'));
		await expectTable(prose, 4, 4);

		await page.getByTestId('item-description-save').click();
		await expect(page.getByTestId('item-description-display')).toBeVisible({ timeout: 15_000 });
	} finally {
		expect((await request.delete(`/api/v2/workspaces/${ws.id}`)).status()).toBe(204);
	}
});

test('markdown editor table actions follow the cursor into an existing table', async ({
	page,
	request,
}, testInfo) => {
	test.setTimeout(90_000);
	const suffix = `mdgate${Date.now()}w${testInfo.workerIndex}`;
	const ws = await createWorkspaceViaAPI(request, generateWorkspace(suffix));
	try {
		const item = await createItemViaAPI(request, ws.id, {
			title: `Table gating ${suffix}`,
			description: 'Intro paragraph.\n\n| A | B |\n| --- | --- |\n| 1 | 2 |\n\nAfter the table.',
		});
		await page.goto(`/workspaces/${ws.id}/items/${item.id}`);
		const display = page.getByTestId('item-description-display');
		await expect(display).toBeVisible({ timeout: 15_000 });
		await display.click();

		const editor = page.getByTestId('item-description-editor');
		const prose = editor.getByTestId('milkdown-content');
		await expect(prose).toBeVisible({ timeout: 15_000 });
		const toolbar = editor.getByTestId('milkdown-toolbar');

		// The editor opens with the cursor at the start, outside the table.
		await expect(toolbar).toHaveAttribute('data-in-table', 'false');
		await editor.getByTestId('milkdown-table-menu').click();
		await expect(page.getByTestId('milkdown-delete-table')).toHaveAttribute('aria-disabled', 'true');
		await page.keyboard.press('Escape');

		// Clicking a cell is a selection-only change, so the toolbar context has
		// to refresh even though the document did not change.
		const { firstCell: cell } = await expectTable(prose, 2, 2);
		await page.mouse.click(cell.x + cell.width / 2, cell.y + cell.height / 2);
		await expect(toolbar).toHaveAttribute('data-in-table', 'true');
		await editor.getByTestId('milkdown-table-menu').click();
		await expect(page.getByTestId('milkdown-delete-table')).not.toHaveAttribute('aria-disabled', 'true');

		await page.getByTestId('milkdown-delete-table').click();
		await expect.poll(() => readTables(prose)).toEqual([]);
	} finally {
		expect((await request.delete(`/api/v2/workspaces/${ws.id}`)).status()).toBe(204);
	}
});
