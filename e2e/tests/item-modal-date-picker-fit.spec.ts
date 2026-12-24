import {
	createCollectionViaAPI,
	createItemViaAPI,
	createWorkspaceViaAPI,
} from '../fixtures/api-helpers';
import { expect, test } from '../fixtures/errors';

// The inline calendar is wider than the item detail sidebar. It must shrink to
// the panel instead of overflowing and being clipped by the modal edge.
test('item modal inline date picker stays inside the modal', async ({ page, request }) => {
	const stamp = `${Date.now()}-${Math.random().toString(36).slice(2, 8)}`;
	const workspace = await createWorkspaceViaAPI(request, {
		name: `Date fit ${stamp}`,
		key: `DF${stamp.toString().slice(-6)}`.toUpperCase(),
		description: 'Playwright date picker fit coverage',
	});
	const item = await createItemViaAPI(request, workspace.id, {
		title: `Dated item ${stamp}`,
	});
	const collection = await createCollectionViaAPI(request, {
		name: `Date fit collection ${stamp}`,
		workspace_id: workspace.id,
		ql_query: `title ~ "${stamp}"`,
	});

	await page.setViewportSize({ width: 1280, height: 800 });
	await page.goto(`/workspaces/${workspace.id}/collections/${collection.id}/tree`);
	await expect(page.getByTestId('tree-view')).toBeVisible();
	await page.getByTestId(`list-cell-key-${item.id}`).click();

	const modal = page.getByTestId('item-detail');
	await expect(modal).toBeVisible();

	await modal.getByTestId('sidebar-scheduling-toggle').click();
	await page.getByTestId('sidebar-date-due-date').click();

	const calendar = page.getByTestId('sidebar-date-due-date-input-calendar');
	await expect(calendar).toBeVisible();

	const modalBox = await modal.boundingBox();
	const calendarBox = await calendar.boundingBox();
	if (!modalBox || !calendarBox) throw new Error('missing bounding boxes');
	expect(calendarBox.x + calendarBox.width).toBeLessThanOrEqual(
		modalBox.x + modalBox.width + 1,
	);
});
