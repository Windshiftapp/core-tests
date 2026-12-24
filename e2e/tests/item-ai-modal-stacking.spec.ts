import { createItemViaAPI, createWorkspaceViaAPI } from '../fixtures/api-helpers';
import { expect, test } from '../fixtures/context-path';
import { BoardPage } from '../pages/board.page';

/**
 * Regression (GH #618): each AI result dialog used a same-tier, non-portaled
 * backdrop, so it painted behind the item-detail modal that is portaled to
 * <body> at the same z-index. The AI dialog now portals above that tier.
 *
 * The item modal stays open, so visibility alone is not enough — a buried
 * dialog still reports visible. The decisive assertion is a hit test at the
 * dialog's own center, then clicking its Close button through Playwright's
 * real hit-target check.
 */
test.describe('AI result dialog above the board item modal', () => {
	test('Catch Me Up is topmost when the item is opened from the board', async ({ page, request }, testInfo) => {
		const stamp = `${Date.now()}${testInfo.workerIndex}${testInfo.repeatEachIndex}`;
		const workspace = await createWorkspaceViaAPI(request, {
			name: `ai-modal-${stamp}`,
			key: `AI${stamp.slice(-6)}`.toUpperCase(),
			description: 'AI result dialog stacking regression',
		});
		const item = await createItemViaAPI(request, workspace.id, {
			title: `AI modal item ${stamp}`,
		});

		// The LLM is an external boundary: enable AI actions and return a canned
		// briefing without contacting a provider. The shell bootstrap carries the
		// AI availability snapshot that gates the actions menu.
		await page.route('**/api/shell-bootstrap*', async (route) => {
			const response = await route.fetch();
			const body = await response.json();
			body.ai = { available: true, chat_enabled: false, features: {} };
			await route.fulfill({ response, json: body });
		});
		await page.route('**/api/ai/status', (route) =>
			route.fulfill({
				status: 200,
				contentType: 'application/json',
				body: JSON.stringify({ available: true, chat_enabled: false, features: {} }),
			}),
		);
		await page.route('**/api/ai/items/*/catch-me-up', (route) =>
			route.fulfill({
				status: 200,
				contentType: 'application/json',
				body: JSON.stringify({ briefing: 'Everything is on track.', item_key: 'AI-1' }),
			}),
		);

		const boardPage = new BoardPage(page);
		await boardPage.goto(String(workspace.id));
		await boardPage.verifyCardExists(item.title);
		await boardPage.clickCard(item.title);

		await expect(page.getByTestId('item-detail-ready')).toBeVisible({ timeout: 10_000 });
		await page.getByTestId('item-ai-actions').click();
		await page.getByTestId('item-ai-catch-me-up').click();

		const aiDialog = page.getByTestId('ai-modal');
		await expect(aiDialog).toBeVisible({ timeout: 10_000 });
		await expect(aiDialog).toContainText('Catch Me Up');
		await expect(aiDialog).toContainText('Everything is on track.');

		// The item modal must still be open; otherwise the hit test is trivial.
		await expect(page.getByTestId('item-detail-ready')).toBeVisible();

		const itemModal = page.getByTestId('item-detail-modal');
		await expect(itemModal).toHaveJSProperty('inert', true);

		// Include the inert item modal in hit testing only while comparing paint order.
		const topmost = await itemModal.evaluate((modal) => {
			modal.removeAttribute('inert');
			try {
				const ai = document.querySelector('[data-testid="ai-modal"]');
				if (!ai) return false;
				const rect = ai.getBoundingClientRect();
				const hit = document.elementFromPoint(rect.left + rect.width / 2, rect.top + 48);
				return hit !== null && ai.contains(hit);
			} finally {
				modal.setAttribute('inert', '');
			}
		});
		expect(topmost, 'AI dialog must paint above the item-detail modal').toBe(true);

		await aiDialog.getByTestId('ai-modal-close').click();
		await expect(aiDialog).toBeHidden();
		await expect(page.getByTestId('item-detail-ready')).toBeVisible();
	});
});
