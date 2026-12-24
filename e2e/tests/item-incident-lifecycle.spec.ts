import {
	addTeamMembersViaAPI,
	createItemViaAPI,
	createTeamViaAPI,
	createWorkspaceViaAPI,
} from "../fixtures/api-helpers";
import { type APIRequestContext, expect, test } from "../fixtures/context-path";
import { createGatedWorkspaceWithSessions, disposeGatedWorkspace } from "../fixtures/role-sessions";
import { generateTeam, generateWorkspace } from "../fixtures/test-data";

const SEC_FETCH = { "Sec-Fetch-Site": "same-origin" };

const STATUS_LABELS: Record<string, string> = {
	triggered: "Triggered",
	acknowledged: "Acknowledged",
	resolved: "Resolved",
};

async function createPolicy(request: APIRequestContext, teamId: number, name: string) {
	const response = await request.post(`/api/teams/${teamId}/on-call/escalation-policies`, {
		headers: SEC_FETCH,
		data: { name, repeat_count: 1 },
	});
	expect(
		response.ok(),
		`create policy: ${response.status()} ${await response.text()}`,
	).toBeTruthy();
	return response.json();
}

test.describe("Item incident lifecycle", () => {
	test("only responders see incident actions, independently of item edit access", async ({
		browser,
		request,
	}) => {
		const suffix = `ir${Date.now()}`;
		const fixture = await createGatedWorkspaceWithSessions(request, browser, suffix, [
			{ label: "viewer", role: "Viewer" },
			{ label: "editor", role: "Editor" },
			{ label: "member", role: "Viewer" },
		]);
		const { viewer, editor, member } = fixture.sessionsByLabel;
		let teamId: number | undefined;
		try {
			const team = await createTeamViaAPI(request, generateTeam(suffix));
			teamId = team.id;
			await addTeamMembersViaAPI(request, team.id, [member.id]);
			await createPolicy(request, team.id, `Policy ${suffix}`);
			const item = await createItemViaAPI(request, fixture.workspaceId, {
				title: `Incident ${suffix}`,
				team_id: team.id,
			});
			const url = `/workspaces/${fixture.workspaceId}/items/${item.id}`;
			await editor.page.goto(url);
			await editor.page.getByTestId("item-incident-trigger").click();
			await expect(editor.page.getByTestId("item-incident-panel")).toBeVisible();
			await viewer.page.goto(url);
			for (const { page } of [editor, viewer]) {
				await expect(page.getByTestId("item-incident-panel")).toHaveAttribute(
					"data-incident-status",
					"triggered",
				);
				await expect(page.getByTestId("item-incident-acknowledge")).toHaveCount(0);
				await expect(page.getByTestId("item-incident-resolve")).toHaveCount(0);
			}

			await member.page.goto(url);
			await member.page.getByTestId("item-incident-acknowledge").click();
			await expect(member.page.getByTestId("item-incident-unacknowledge")).toBeVisible();
			await viewer.page.reload();
			await expect(viewer.page.getByTestId("item-incident-panel")).toHaveAttribute(
				"data-incident-status",
				"acknowledged",
			);
			await expect(viewer.page.getByTestId("item-incident-unacknowledge")).toHaveCount(0);
			await expect(viewer.page.getByTestId("item-incident-resolve")).toHaveCount(0);
			await member.page.getByTestId("item-incident-resolve").click();
			await expect(member.page.getByTestId("item-incident-panel")).toHaveAttribute(
				"data-incident-status",
				"resolved",
			);
		} finally {
			await disposeGatedWorkspace(request, fixture);
			if (teamId) {
				const deleted = await request.delete(`/api/teams/${teamId}`, { headers: SEC_FETCH });
				expect(deleted.ok()).toBeTruthy();
			}
		}
	});


	test("hides declare incident until the team has an active escalation policy", async ({
		page,
		request,
	}) => {
		const suffix = `${Date.now()}-${Math.floor(Math.random() * 10000)}`;
		const workspace = await createWorkspaceViaAPI(
			request,
			generateWorkspace(`inc-hide-${suffix}`),
		);
		const team = await createTeamViaAPI(request, generateTeam(`inc-hide-${suffix}`));
		const item = await createItemViaAPI(request, workspace.id, {
			title: `Incident hidden ${suffix}`,
			team_id: team.id,
		});

		await page.goto(`/workspaces/${workspace.id}/items/${item.id}`);
		await expect(page.getByTestId("item-incident-none")).toHaveCount(0);
		await expect(page.getByTestId("item-incident-trigger")).toHaveCount(0);

		const policy = await createPolicy(request, team.id, `Incident policy ${suffix}`);
		await page.reload();
		await expect(page.getByTestId("item-incident-trigger")).toBeVisible();

		const deactivated = await request.put(`/api/on-call/escalation-policies/${policy.id}`, {
			headers: SEC_FETCH,
			data: { name: `Incident policy ${suffix}`, repeat_count: 1, is_active: false },
		});
		expect(deactivated.ok()).toBeTruthy();
		await page.reload();
		await expect(page.getByTestId("item-incident-trigger")).toHaveCount(0);
	});

	test("declares, acknowledges, and resolves an incident on a work item", async ({
		page,
		request,
	}) => {
		const suffix = `${Date.now()}-${Math.floor(Math.random() * 10000)}`;
		const workspace = await createWorkspaceViaAPI(
			request,
			generateWorkspace(`inc-${suffix}`),
		);
		const team = await createTeamViaAPI(request, generateTeam(`inc-${suffix}`));
		await createPolicy(request, team.id, `Incident policy ${suffix}`);

		const item = await createItemViaAPI(request, workspace.id, {
			title: `Incident item ${suffix}`,
			team_id: team.id,
		});

		// An item without an incident must not probe the incident endpoint.
		const incidentGets: string[] = [];
		page.on("request", (req) => {
			if (req.method() === "GET" && /\/api\/items\/\d+\/incident$/.test(req.url())) {
				incidentGets.push(req.url());
			}
		});

		await page.goto(`/workspaces/${workspace.id}/items/${item.id}`);

		const panel = page.getByTestId("item-incident-panel");
		const trigger = page.getByTestId("item-incident-trigger");
		await expect(trigger).toBeVisible();
		expect(incidentGets).toEqual([]);

		const triggerResponse = page.waitForResponse(
			(res) =>
				res.request().method() === "POST" &&
				/\/api\/items\/\d+\/incident$/.test(res.url()),
		);
		await trigger.click();
		expect((await triggerResponse).status()).toBe(201);

		await expect(panel).toBeVisible();
		await expect(panel.getByTestId("item-incident-status")).toHaveText(
			STATUS_LABELS.triggered,
		);

		const ackResponse = page.waitForResponse(
			(res) =>
				res.request().method() === "POST" &&
				/\/api\/items\/\d+\/incident\/acknowledge$/.test(res.url()),
		);
		await page.getByTestId("item-incident-acknowledge").click();
		expect((await ackResponse).status()).toBe(200);
		await expect(panel.getByTestId("item-incident-status")).toHaveText(
			STATUS_LABELS.acknowledged,
		);

		const resolveResponse = page.waitForResponse(
			(res) =>
				res.request().method() === "POST" &&
				/\/api\/items\/\d+\/incident\/resolve$/.test(res.url()),
		);
		await page.getByTestId("item-incident-resolve").click();
		expect((await resolveResponse).status()).toBe(200);
		await expect(panel.getByTestId("item-incident-status")).toHaveText(
			STATUS_LABELS.resolved,
		);

		// Resolving releases the item's incident pointer (WI-1536), so a reload
		// shows no active incident and the declare control returns.
		await page.reload();
		await expect(page.getByTestId("item-incident-panel")).toHaveCount(0);
		await expect(page.getByTestId("item-incident-trigger")).toBeVisible();
	});
});
