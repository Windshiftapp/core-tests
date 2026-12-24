import { createItemViaAPI, createWorkspaceViaAPI } from '../fixtures/api-helpers';
import { expect, test } from '../fixtures/context-path';
import { generateWorkspace } from '../fixtures/test-data';

/**
 * GFM task lists in the item description editor.
 *
 * Regression: Milkdown serializes task items without an <input>, so the editor
 * used to render plain bullets. The marker is now a focusable checkbox. These
 * assertions cover the review findings:
 *  - the Task List toolbar button converts the current block into a task,
 *  - Space toggles the marker and keeps keyboard focus for repeated presses,
 *  - saving immediately after a toggle persists the live document (the bound
 *    content is updated by a 200 ms debounce),
 *  - Ctrl/Cmd+Enter (save) does not flip a focused checkbox,
 *  - a synthesized click (assistive technology) toggles the marker.
 */
test('item description task lists toggle and persist through save @critical-browser', async ({
	page,
	request,
}, testInfo) => {
	test.setTimeout(60_000);
	const suffix = `tasklist${Date.now()}w${testInfo.workerIndex}`;
	const ws = await createWorkspaceViaAPI(request, generateWorkspace(suffix));
	try {
		const item = await createItemViaAPI(request, ws.id, {
			title: `Task list ${suffix}`,
			description: 'Errands for the day.',
		});

		await page.goto(`/workspaces/${ws.id}/items/${item.id}`);
		const display = page.getByTestId('item-description-display');
		await expect(display).toBeVisible({ timeout: 15_000 });
		await display.click();

		const editor = page.getByTestId('item-description-editor');
		await expect(editor).toBeVisible({ timeout: 15_000 });
		await expect(editor.getByTestId('milkdown-content')).toBeVisible({ timeout: 15_000 });

		// The Task List toolbar button turns the paragraph into a task item.
		await editor.getByTestId('milkdown-toggle-task-list').click();
		const marker = editor.getByTestId('milkdown-task-marker');
		await expect(marker).toHaveCount(1);
		await expect(marker).toHaveAttribute('data-checked', 'false');

		// A real pointer click on the marker gutter toggles it. The box sits in
		// the list's marker gutter, left of the item text.
		const box = await marker.boundingBox();
		await page.mouse.click(box.x - 12, box.y + 10);
		await expect(marker).toHaveAttribute('data-checked', 'true');
		await page.mouse.click(box.x - 12, box.y + 10);
		await expect(marker).toHaveAttribute('data-checked', 'false');

		// Space toggles the marker and focus stays put, so it can be pressed again.
		await marker.focus();
		await expect(marker).toBeFocused();
		await page.keyboard.press('Space');
		await expect(marker).toHaveAttribute('data-checked', 'true');
		await expect(marker).toBeFocused();
		await page.keyboard.press('Space');
		await expect(marker).toHaveAttribute('data-checked', 'false');
		await expect(marker).toBeFocused();
		await page.keyboard.press('Space');
		await expect(marker).toHaveAttribute('data-checked', 'true');
		await expect(marker).toBeFocused();

		// Save immediately via the shortcut. The live document must persist, and
		// Ctrl/Cmd+Enter must not flip the focused checkbox.
		await page.keyboard.press('ControlOrMeta+Enter');
		await expect(display).toBeVisible({ timeout: 15_000 });
		await expect(display.getByTestId('milkdown-task-marker')).toHaveAttribute(
			'data-checked',
			'true',
		);

		// A synthesized click (no mousedown), as sent by assistive technology,
		// toggles the marker.
		await display.click();
		const reopened = page.getByTestId('item-description-editor');
		const reopenedMarker = reopened.getByTestId('milkdown-task-marker');
		await expect(reopenedMarker).toHaveAttribute('data-checked', 'true');
		await reopenedMarker.evaluate((el) =>
			el.dispatchEvent(new MouseEvent('click', { bubbles: true, cancelable: true, detail: 0 })),
		);
		await expect(reopenedMarker).toHaveAttribute('data-checked', 'false');

		await page.getByTestId('item-description-save').click();
		await expect(display).toBeVisible({ timeout: 15_000 });
		await expect(display.getByTestId('milkdown-task-marker')).toHaveAttribute(
			'data-checked',
			'false',
		);

		await page.reload();
		await expect(display.getByTestId('milkdown-task-marker')).toHaveAttribute(
			'data-checked',
			'false',
		);
	} finally {
		expect((await request.delete(`/api/v2/workspaces/${ws.id}`)).status()).toBe(204);
	}
});
