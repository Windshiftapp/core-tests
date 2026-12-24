import { randomUUID } from 'node:crypto';
import type { Page } from '@playwright/test';
import {
	createItemViaAPI,
	createWorkspaceViaAPI,
	listItemTypesViaAPI,
	listWorkspaceItemTypesViaAPI,
} from '../fixtures/api-helpers';
import { expect, test } from '../fixtures/context-path';
import { generateWorkspace } from '../fixtures/test-data';

const SEC_FETCH = { 'Sec-Fetch-Site': 'same-origin' };

type ItemType = { id: number; name: string; hierarchy_level: number };

/** A workspace-bound type that accepts children (next level or generic subtask). */
function parentTypeFor(types: ItemType[]): ItemType {
	const parent = types.find(
		(candidate) =>
			candidate.hierarchy_level >= 0 &&
			types.some(
				(child) =>
					child.hierarchy_level === -1 ||
					child.hierarchy_level === candidate.hierarchy_level + 1,
			),
	);
	if (!parent) throw new Error('No workspace item type accepts children');
	return parent;
}

async function openCreateModal(page: Page) {
	await page.locator('#global-create-button').click();
	await expect(page.getByTestId('create-modal')).toBeVisible();
	await expect(page.locator('#work-item-title')).toBeVisible();
}

async function openParentPicker(page: Page) {
	await page.getByTestId('create-parent-chip').click();
	await expect(page.getByTestId('create-parent-chip-dropdown')).toBeVisible();
}

function parentOption(page: Page, text: string) {
	return page.getByTestId('create-parent-chip-option').filter({ hasText: text });
}

/**
 * The create modal's header is a searchable parent picker. Empty input browses
 * the workspace's open items that can accept children; a query runs a
 * server-side search. Picking an item creates the new work item as its child,
 * and "New work item (no parent)" clears the selection.
 */
test('create modal parent picker browses, searches, links a parent, and resets', async ({
	page,
	request,
}) => {
	const suffix = randomUUID().slice(0, 8);
	const workspace = await createWorkspaceViaAPI(
		request,
		generateWorkspace(`parent-picker-${suffix}`),
	);
	const types = (await listWorkspaceItemTypesViaAPI(request, workspace.id)) as ItemType[];
	const parentType = parentTypeFor(types);

	const parentTitle = `Parent ${suffix}: ${'a long work item title '.repeat(6).trim()}`;
	const parent = await createItemViaAPI(request, workspace.id, {
		title: parentTitle,
		item_type_id: parentType.id,
	});

	await page.goto(`/workspaces/${workspace.id}/backlog`);
	await openCreateModal(page);

	// The static heading is replaced by the picker for top-level work items.
	await expect(page.getByTestId('create-modal-heading')).toHaveCount(0);
	const parentChip = page.getByTestId('create-parent-chip');
	await expect(parentChip).toBeVisible();

	// Empty input browses the workspace's open items.
	await openParentPicker(page);
	await expect(parentOption(page, parentTitle)).toBeVisible({ timeout: 10_000 });
	await expect(parentOption(page, 'New work item (no parent)')).toBeVisible();
	const dropdown = page.getByTestId('create-parent-chip-dropdown');
	await expect
		.poll(() => dropdown.evaluate((el) => el.getBoundingClientRect().width))
		.toBeLessThanOrEqual(448);

	// A query narrows the list to the matching parent.
	await page.getByTestId('create-parent-chip-search').fill(suffix);
	await expect(parentOption(page, parentTitle)).toBeVisible();

	// Selecting shows the parent on the trigger.
	await parentOption(page, parentTitle).click();
	await expect(parentChip).toContainText(parentTitle);

	// "New work item (no parent)" clears the selection back to the placeholder.
	await openParentPicker(page);
	await parentOption(page, 'New work item (no parent)').click();
	await expect(parentChip).not.toContainText(parentTitle);
	await expect(parentChip).toContainText('New Work Item');

	// Picking again and submitting creates the item under the parent.
	await openParentPicker(page);
	await page.getByTestId('create-parent-chip-search').fill(suffix);
	await parentOption(page, parentTitle).click();
	await expect(parentChip).toContainText(parentTitle);

	const childTitle = `Child ${suffix}`;
	await page.locator('#work-item-title').fill(childTitle);
	const createResponse = page.waitForResponse(
		(response) =>
			response.url().endsWith('/api/v2/items') &&
			response.request().method() === 'POST' &&
			response.ok(),
	);
	await page.locator('#create-modal-submit').click();
	const created = (await (await createResponse).json()).data as {
		id: number;
		parent_id: number | null;
	};
	expect(created.parent_id).toBe(parent.id);
});

/**
 * Candidate parents are scoped to the selected workspace: switching the
 * workspace clears a picked parent so it cannot leak across workspaces.
 */
test('create modal parent picker clears the parent when the workspace changes', async ({
	page,
	request,
}) => {
	const suffix = randomUUID().slice(0, 8);
	const first = await createWorkspaceViaAPI(request, generateWorkspace(`pp-a-${suffix}`));
	const second = await createWorkspaceViaAPI(request, generateWorkspace(`pp-b-${suffix}`));

	const types = (await listWorkspaceItemTypesViaAPI(request, first.id)) as ItemType[];
	const parentType = parentTypeFor(types);
	const parentTitle = `Parent ${suffix}`;
	await createItemViaAPI(request, first.id, {
		title: parentTitle,
		item_type_id: parentType.id,
	});

	await page.goto(`/workspaces/${first.id}/backlog`);
	await openCreateModal(page);
	const parentChip = page.getByTestId('create-parent-chip');

	await openParentPicker(page);
	await parentOption(page, parentTitle).click();
	await expect(parentChip).toContainText(parentTitle);

	// Switch to the other workspace through the header's workspace picker.
	await page.getByTestId('create-workspace-chip').click();
	await expect(page.getByTestId('create-workspace-chip-dropdown')).toBeVisible();
	await page
		.getByTestId('create-workspace-chip-option')
		.filter({ hasText: second.key })
		.first()
		.click();

	await expect(parentChip).not.toContainText(parentTitle);
	await expect(parentChip).toContainText('New Work Item');
});

/**
 * Candidates are scoped to the workspace's configuration set, not the global
 * catalog: a parent whose child types this workspace does not bind is not
 * offered, so picking one can never leave the type field with no options.
 */
test('create modal parent picker only offers parents whose children the workspace binds', async ({
	page,
	request,
}) => {
	const suffix = randomUUID().slice(0, 8);
	const workspace = await createWorkspaceViaAPI(
		request,
		generateWorkspace(`pp-config-${suffix}`),
	);

	const globalTypes = (await listItemTypesViaAPI(request)) as ItemType[];
	const initiative = globalTypes.find((type) => type.hierarchy_level === 0);
	const epic = globalTypes.find((type) => type.hierarchy_level === 1);
	if (!initiative || !epic) throw new Error('Catalog needs a level-0 and a level-1 type');

	// Bind only Initiative and Epic. Initiative's child (Epic) is bound, so an
	// Initiative can be a parent; Epic's children (level 2 / generic subtask)
	// are not, so an Epic cannot.
	const configSetResponse = await request.post('/api/configuration-sets', {
		headers: SEC_FETCH,
		data: {
			name: `pp-config-${suffix}`,
			description: 'e2e parent-picker config scope',
			workspace_ids: [workspace.id],
			item_type_configs: [{ item_type_id: initiative.id }, { item_type_id: epic.id }],
		},
	});
	expect(
		configSetResponse.ok(),
		`config set: ${configSetResponse.status()} ${await configSetResponse.text()}`,
	).toBeTruthy();
	const configSetId = ((await configSetResponse.json()) as { id: number }).id;

	try {
		const initiativeItem = await createItemViaAPI(request, workspace.id, {
			title: `Initiative ${suffix}`,
			item_type_id: initiative.id,
		});
		const epicItem = await createItemViaAPI(request, workspace.id, {
			title: `Epic ${suffix}`,
			item_type_id: epic.id,
		});

		await page.goto(`/workspaces/${workspace.id}/backlog`);
		await openCreateModal(page);
		await openParentPicker(page);

		await expect(parentOption(page, initiativeItem.title)).toBeVisible({ timeout: 10_000 });
		await expect(parentOption(page, epicItem.title)).toHaveCount(0);
	} finally {
		await request.delete(`/api/configuration-sets/${configSetId}`, { headers: SEC_FETCH });
	}
});
