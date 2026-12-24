import { randomUUID } from "node:crypto";
import { authenticateAdminRequest, createItemViaAPI, createWorkspaceViaAPI } from "../fixtures/api-helpers";
import { expect, test } from "../fixtures/context-path";
import { deleteCapabilityPlugins, installAssetPlugin } from "../fixtures/plugin-zip";
import { generateItem, generateWorkspace } from "../fixtures/test-data";

const headers = { "Sec-Fetch-Site": "same-origin" };

test("plugin navigation and an item menu reveal the right scoped content", async ({ page, request }) => {
	const name = `frag${randomUUID().slice(0, 8)}`;
	await authenticateAdminRequest(request);
	const workspace = await createWorkspaceViaAPI(request, generateWorkspace(name));
	try {
		const item = await createItemViaAPI(request, workspace.id, generateItem(workspace.id, name));
		await installAssetPlugin(request, name, [], {
			"index.html": '<div data-testid="context"></div><script src="app.js"></script>',
			"app.js": `window.addEventListener('message', ({data}) => {
				if (data.type==='host:fragmentInit') document.querySelector('[data-testid=context]').textContent =
					data.point + ':' + (data.context.itemId || data.context.workspaceId || data.context.userId);
			}); window.parent.postMessage({type:'plugin:ready'}, location.origin);`,
		}, [
			{ point: "workspace.navigation", id: "tool", label: "Tool", component: "index.html" },
			{ point: "item.detail.tab", id: "activity", label: "Activity", component: "index.html" },
			{ point: "item.detail.toolbar", id: "details", label: "Details", component: "index.html" },
			{ point: "profile.tab", id: "preferences", label: "Preferences", component: "index.html" },
			{ point: "workspace.settings.tab", id: "settings", label: "Settings", component: "index.html" },
			{ point: "item.detail.actions", id: "group", label: "Delivery", kind: "section" },
			{ point: "item.detail.actions", id: "open", label: "Show", section: `${name}:group`, target: { reveal: `${name}:report` } },
			{ point: "item.detail.sidebar", id: "report", label: "Report", component: "index.html" },
		]);
		await page.goto(`/workspaces/${workspace.id}/items/${item.id}`);
		const context = page.getByTestId("plugin-fragment-frame").contentFrame().getByTestId("context");
		await expect(page.getByTestId(`fragment-${name}-report`)).toBeAttached();
		await expect(page.getByTestId("plugin-fragment-frame")).toHaveCount(0);
		await page.getByTestId(`fragment-${name}-details`).click();
		await expect(context).toHaveText(`item.detail.toolbar:${item.id}`);
		await page.keyboard.press("Escape");
		await expect(page.getByTestId("plugin-fragment-frame")).toHaveCount(0);
		await page.getByTestId("item-detail-actions-menu").click();
		await page.getByTestId(`fragment-${name}-open`).click();
		await expect(context).toHaveText(`item.detail.sidebar:${item.id}`);
		await page.getByTestId(`fragment-${name}-tool`).click();
		await expect(context).toHaveText(`workspace.navigation:${workspace.id}`);
		await page.reload();
		await expect(context).toHaveText(`workspace.navigation:${workspace.id}`);
		await page.goto(`/workspaces/${workspace.id}/settings/general`);
		await page.getByTestId(`fragment-${name}-settings`).click();
		await expect(context).toHaveText(`workspace.settings.tab:${workspace.id}`);
		await page.goto(`/workspaces/${workspace.id}/items/${item.id}?tab=${name}:activity`);
		await expect(context).toHaveText(`item.detail.tab:${item.id}`);
		await page.goto("/profile");
		await page.getByTestId(`fragment-${name}-preferences`).click();
		await expect(context).toHaveText(/^profile\.tab:\d+$/);
	} finally {
		await deleteCapabilityPlugins(request, name);
		expect((await request.delete(`/api/v2/workspaces/${workspace.id}`, { headers })).status()).toBe(204);
	}
});

test("a workspace widget added from the catalog keeps its plugin and scope after reload", async ({ page, request }) => {
	const name = `widget${randomUUID().slice(0, 8)}`;
	await authenticateAdminRequest(request);
	const workspace = await createWorkspaceViaAPI(request, generateWorkspace(name));
	const path = `/api/workspaces/${workspace.id}/homepage/layout`;
	try {
		await installAssetPlugin(request, name, [], {
			"widget.html": '<div data-testid="scope"></div><script src="widget.js"></script>',
			"widget.js": `window.addEventListener('message', ({ data }) => {
				if (data.type === 'host:fragmentInit') document.querySelector('[data-testid=scope]').textContent =
					data.context.config.key + '/' + data.context.workspaceId;
			}); parent.postMessage({type: 'plugin:ready'}, location.origin);`,
		}, [{ point: "workspace.overview.widget", id: "status", label: "Status", component: "widget.html" }]);
		const setup = await request.put(path, {
			headers,
			data: {
				sections: [{ id: "empty", title: "Empty", display_order: 0, widget_ids: [] }],
				widgets: [],
			},
		});
		expect(setup.ok()).toBeTruthy();
		await page.goto(`/workspaces/${workspace.id}/overview`);
		await page.getByTestId("workspace-dashboard-customize").click();
		await page.getByTestId("customization-category-additional").click();
		const saved = page.waitForResponse(response =>
			response.request().method() === "PUT" && response.url().endsWith(path));
		const card = page.getByTestId(`widget-catalog-plugin:${name}:status`);
		await card.dragTo(page.getByTestId("widget-section-empty"), { steps: 16 });
		expect((await saved).ok()).toBeTruthy();
		await page.reload();
		const frame = page.getByTestId("plugin-fragment-frame").contentFrame();
		await expect(frame.getByTestId("scope")).toHaveText(`${name}:status/${workspace.id}`);
	} finally {
		await deleteCapabilityPlugins(request, name);
		expect((await request.delete(`/api/v2/workspaces/${workspace.id}`, { headers })).status()).toBe(204);
	}
});
