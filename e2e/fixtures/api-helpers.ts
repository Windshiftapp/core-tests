import { type APIRequestContext, expect } from "./context-path";

const BASE_URL = process.env.BASE_URL || "http://localhost:8080";

const defaultHeaders = {
	"Sec-Fetch-Site": "same-origin",
};

const LOGIN_POLICY_WAIT_MS = 90_000;
const LOGIN_POLICY_RETRY_MS = 250;

/**
 * Authenticate a standalone setup client with its own IP-bound session.
 *
 * `passkey-rollout` and `permissions-live-change` swap the instance-wide auth
 * policy under a global lock, so a password login from another worker can land
 * inside that window and be refused with `passkey_required`. Wait for the
 * policy to be handed back instead of failing the caller.
 */
export async function authenticateAdminRequest(
	request: APIRequestContext,
): Promise<void> {
	const deadline = Date.now() + LOGIN_POLICY_WAIT_MS;
	for (;;) {
		const response = await request.post(`${BASE_URL}/api/auth/login`, {
			data: {
				email_or_username: "admin",
				password: "TestPass123!",
				remember_me: false,
			},
		});
		if (response.ok()) return;
		const body = await response.text();
		const transientPolicy = body.includes("passkey_required");
		if (!transientPolicy || Date.now() > deadline) {
			expect(response.ok(), `admin API login failed (${response.status()}): ${body}`).toBeTruthy();
			return;
		}
		await new Promise((resolve) => setTimeout(resolve, LOGIN_POLICY_RETRY_MS));
	}
}

/**
 * Create a workspace via the API (bypasses UI for faster test setup)
 */
export async function createWorkspaceViaAPI(
	request: APIRequestContext,
	data: {
		name: string;
		key: string;
		description: string;
		time_project_id?: number;
	},
) {
	const response = await request.post(`${BASE_URL}/api/v2/workspaces`, {
		headers: defaultHeaders,
		data,
	});
	expect(
		response.ok(),
		`create workspace failed (${response.status()}): ${await response.text()}`,
	).toBeTruthy();
	const body = await response.json();
	return body.data;
}

/**
 * List item types via the API (global catalog). Returns the raw array.
 */
export async function listItemTypesViaAPI(request: APIRequestContext) {
	const response = await request.get(`${BASE_URL}/api/v2/item-types`, {
		headers: defaultHeaders,
	});
	expect(response.ok()).toBeTruthy();
	const body = await response.json();
	return body.data ?? [];
}

/**
 * List the item types bound to a workspace's configuration set. New
 * workspaces bind a subset of the global catalog, so UI assertions must use
 * this instead of the global list.
 */
export async function listWorkspaceItemTypesViaAPI(
	request: APIRequestContext,
	workspaceId: number,
) {
	const response = await request.get(
		`${BASE_URL}/api/v2/workspaces/${workspaceId}/item-types`,
		{ headers: defaultHeaders },
	);
	expect(response.ok()).toBeTruthy();
	const body = await response.json();
	return body.data ?? [];
}

// Mirrors models.DefaultWorkspaceNavItemIDs: the workspace nav set a scope gets
// without an explicit override (the support queue is opt-in).
const DEFAULT_WORKSPACE_NAV_IDS = [
	"backlog",
	"board",
	"list",
	"tree",
	"map",
	"roadmap",
	"agents",
	"iterations",
	"milestones",
	"analytics",
	"actions",
	"pages",
];

/**
 * Enable the support queue for a workspace. The queue is opt-in since the
 * helpdesk nav preset, so a direct /queue navigation redirects to the default
 * view unless the workspace's view settings include it.
 */
export async function enableWorkspaceQueueViaAPI(
	request: APIRequestContext,
	workspaceId: number,
): Promise<void> {
	const path = `${BASE_URL}/api/v2/workspaces/${workspaceId}/board-configuration`;
	const existing = await request.get(path, { headers: defaultHeaders });
	let config: Record<string, any> = {};
	if (existing.ok()) {
		const body = await existing.json();
		config = body.data ?? body ?? {};
	}
	const existingViews = config.view_settings?.enabled_views as
		| string[]
		| undefined;
	const enabledViews = [
		...new Set([...(existingViews ?? DEFAULT_WORKSPACE_NAV_IDS), "queue"]),
	];
	const payload = {
		columns: config.columns ?? [],
		backlog_status_ids: config.backlog_status_ids ?? [],
		list_columns: config.list_columns ?? [],
		card_fields: config.card_fields ?? [],
		roadmap_config: config.roadmap_config ?? null,
		show_rightmost_column_last_50:
			config.show_rightmost_column_last_50 ?? false,
		completed_item_retention_days:
			config.completed_item_retention_days ?? null,
		view_settings: { enabled_views: enabledViews },
	};
	const response = await request.put(path, {
		headers: defaultHeaders,
		data: payload,
	});
	expect(
		response.ok(),
		`enable workspace queue failed (${response.status()}): ${await response.text()}`,
	).toBeTruthy();
}

/**
 * Create a work item template via the cookie-auth admin API (WI-438).
 */
export async function createTemplateViaAPI(
	request: APIRequestContext,
	data: {
		workspace_id: number;
		name: string;
		description_body: string;
		mode?: "selectable" | "mandatory";
		is_active?: boolean;
		item_type_ids?: number[];
	},
) {
	const { workspace_id: workspaceId, ...body } = data;
	const response = await request.post(
		`${BASE_URL}/api/v2/workspaces/${workspaceId}/item-templates`,
		{
			headers: defaultHeaders,
			data: { mode: "selectable", is_active: true, item_type_ids: [], ...body },
		},
	);
	expect(response.ok()).toBeTruthy();
	const responseBody = await response.json();
	return responseBody.data;
}

/**
 * Create an item via the API (bypasses UI for faster test setup)
 */
export async function createItemViaAPI(
	request: APIRequestContext,
	workspaceId: number,
	data: {
		title: string;
		description?: string;
		status_id?: number;
		priority_id?: number;
		item_type_id?: number;
		assignee_id?: number;
		team_id?: number;
		parent_id?: number;
		start_date?: string;
		end_date?: string;
		custom_field_values?: Record<string, unknown>;
		milestone_ids?: number[];
		label_ids?: number[];
	},
) {
	const response = await request.post(`${BASE_URL}/api/v2/items`, {
		headers: defaultHeaders,
		data: { ...data, workspace_id: workspaceId },
	});
	expect(response.ok()).toBeTruthy();
	const body = await response.json();
	return body.data;
}

/** Create large fixtures through the API without serial round-trip overhead. */
export async function createItemsViaAPI(
	request: APIRequestContext,
	workspaceId: number,
	items: Array<Parameters<typeof createItemViaAPI>[2]>,
) {
	const rows = [];
	for (let offset = 0; offset < items.length; offset += 8) {
		const batch = await Promise.allSettled(
			items.slice(offset, offset + 8).map((item) => createItemViaAPI(request, workspaceId, item)),
		);
		for (const result of batch) {
			if (result.status === "rejected") throw result.reason;
			rows.push(result.value);
		}
	}
	return rows;
}

/**
 * Create a user via the API (bypasses UI for faster test setup).
 *
 * The `password_hash` field carries the plaintext password — the backend
 * (CreateUserRequest in handlers/users.go) hashes it server-side under the
 * `password` JSON key, so we remap here. Without this remap the user is
 * created with a NULL password_hash and cannot log in.
 *
 * Since core commit 73b2b39 the backend hard-codes is_active=false on
 * create (defense-in-depth against mass-assigned activation). So tests that
 * want a login-ready user have to follow up with POST /users/{id}/activate.
 * This helper does that automatically unless `is_active: false` is requested.
 */
export async function createUserViaAPI(
	request: APIRequestContext,
	data: {
		email: string;
		username: string;
		first_name: string;
		last_name: string;
		password_hash: string;
		is_active?: boolean;
	},
) {
	const { password_hash, is_active = true, ...rest } = data;
	const response = await request.post(`${BASE_URL}/api/users`, {
		headers: defaultHeaders,
		data: {
			...rest,
			password: password_hash,
		},
	});
	expect(response.ok()).toBeTruthy();
	const user = await response.json();
	if (is_active) {
		const activateResp = await request.post(
			`${BASE_URL}/api/users/${user.id}/activate`,
			{ headers: defaultHeaders },
		);
		expect(
			activateResp.ok(),
			`activate user ${user.id} failed (status ${activateResp.status()})`,
		).toBeTruthy();
	}
	return user;
}

/**
 * Create a team via the API (bypasses UI for faster test setup)
 */
export async function createTeamViaAPI(
	request: APIRequestContext,
	data: {
		name: string;
		description?: string;
		member_ids?: number[];
	},
) {
	const response = await request.post(`${BASE_URL}/api/teams`, {
		headers: defaultHeaders,
		data,
	});
	expect(response.ok()).toBeTruthy();
	return response.json();
}

/**
 * Add existing users to a team. On-call layer members and overrides must be
 * team members, so callers add the users before assigning them.
 */
export async function addTeamMembersViaAPI(
	request: APIRequestContext,
	teamId: number,
	userIds: number[],
) {
	const response = await request.post(`${BASE_URL}/api/teams/${teamId}/members`, {
		headers: defaultHeaders,
		data: { user_ids: userIds, role: "member" },
	});
	expect(
		response.ok(),
		`add team members failed (${response.status()}): ${await response.text()}`,
	).toBeTruthy();
}

/**
 * Create a group via the API (bypasses UI for faster test setup)
 */
export async function createGroupViaAPI(
	request: APIRequestContext,
	data: {
		name: string;
		description?: string;
	},
) {
	const response = await request.post(`${BASE_URL}/api/v2/admin/groups`, {
		headers: defaultHeaders,
		data,
	});
	expect(response.ok()).toBeTruthy();
	const body = await response.json();
	return body.data;
}

/**
 * List all custom fields via the API
 */
export async function listCustomFieldsViaAPI(request: APIRequestContext) {
	const response = await request.get(`${BASE_URL}/api/v2/custom-fields`, {
		headers: defaultHeaders,
	});
	expect(response.ok()).toBeTruthy();
	const body = await response.json();
	return body.data || body;
}

/**
 * Create a custom field via the API (bypasses UI for faster test setup).
 * Uses the v2 contract; the response wraps the field in `custom_field`.
 */
export async function createCustomFieldViaAPI(
	request: APIRequestContext,
	data: {
		name?: string;
		field_name?: string;
		field_type: string;
		description?: string;
		required?: boolean;
		options?: string;
		field_config?: Record<string, unknown>;
	},
) {
	const { field_name, ...rest } = data;
	const response = await request.post(`${BASE_URL}/api/v2/custom-fields`, {
		headers: defaultHeaders,
		data: {
			...rest,
			name: data.name ?? field_name,
		},
	});
	expect(
		response.ok(),
		`create custom field failed (${response.status()}): ${await response.text()}`,
	).toBeTruthy();
	const body = await response.json();
	return body.data?.custom_field ?? body.data ?? body;
}

/**
 * Delete a custom field via the API (v2).
 */
export async function deleteCustomFieldViaAPI(
	request: APIRequestContext,
	fieldId: number,
) {
	const response = await request.delete(
		`${BASE_URL}/api/v2/custom-fields/${fieldId}`,
		{
			headers: defaultHeaders,
		},
	);
	expect(response.ok()).toBeTruthy();
}

/**
 * List all priorities via the API
 */
export async function listPrioritiesViaAPI(request: APIRequestContext) {
	const response = await request.get(`${BASE_URL}/api/v2/priorities`, {
		headers: defaultHeaders,
	});
	expect(response.ok()).toBeTruthy();
	const body = await response.json();
	return body.data ?? [];
}

/**
 * Create a priority via the API (bypasses UI for faster test setup)
 */
export async function createPriorityViaAPI(
	request: APIRequestContext,
	data: {
		name: string;
		description?: string;
		icon?: string;
		color?: string;
		sort_order?: number;
		is_default?: boolean;
	},
) {
	const response = await request.post(`${BASE_URL}/api/v2/priorities`, {
		headers: defaultHeaders,
		data,
	});
	expect(response.ok()).toBeTruthy();
	const body = await response.json();
	return body.data;
}

/**
 * Delete a priority via the API
 */
export async function deletePriorityViaAPI(
	request: APIRequestContext,
	priorityId: number,
) {
	const response = await request.delete(
		`${BASE_URL}/api/v2/priorities/${priorityId}`,
		{
			headers: defaultHeaders,
		},
	);
	expect(response.ok()).toBeTruthy();
}

/**
 * Create a customer organisation via the API
 */
export async function createCustomerOrgViaAPI(
	request: APIRequestContext,
	data: { name: string; email?: string; active?: boolean },
) {
	const response = await request.post(
		`${BASE_URL}/api/customer-organisations`,
		{
			headers: defaultHeaders,
			data: { ...data, active: data.active ?? true },
		},
	);
	expect(response.ok()).toBeTruthy();
	return response.json();
}

/**
 * Create a time project via the API
 */
export async function createTimeProjectViaAPI(
	request: APIRequestContext,
	data: {
		name: string;
		customer_id: number;
		status?: string;
		description?: string;
	},
) {
	const response = await request.post(`${BASE_URL}/api/v2/time/projects`, {
		headers: defaultHeaders,
		data: { ...data, status: data.status ?? "Active" },
	});
	expect(response.ok()).toBeTruthy();
	const body = await response.json();
	return body.data;
}

/**
 * List link types. The server seeds seven system link types on init:
 * Tests (id 1), Implements (2), Depends On (3), Relates To (4), Links To (5),
 * Duplicates (6), Child Of (7).
 */
export async function listLinkTypesViaAPI(request: APIRequestContext) {
	const response = await request.get(`${BASE_URL}/api/v2/link-types`, {
		headers: defaultHeaders,
	});
	expect(response.ok()).toBeTruthy();
	const body = await response.json();
	return (body.data ?? body) as Array<{
		id: number;
		name: string;
		active?: boolean;
	}>;
}

/**
 * Create a link between two entities via the API. Accepts the same payload
 * shape as the handler: link_type_id + source/target type+id. Returns the
 * created link record.
 */
export async function createLinkViaAPI(
	request: APIRequestContext,
	data: {
		link_type_id: number;
		source_type: "item" | "test_case" | "asset";
		source_id: number;
		target_type: "item" | "test_case" | "asset";
		target_id: number;
	},
) {
	const response = await request.post(`${BASE_URL}/api/v2/links`, {
		headers: defaultHeaders,
		data,
	});
	expect(response.ok()).toBeTruthy();
	const body = await response.json();
	return body.data;
}

/**
 * List outgoing and incoming links for an item. Returns
 * { outgoing: [...], incoming: [...] }.
 */
export async function listLinksForItemViaAPI(
	request: APIRequestContext,
	itemId: number,
) {
	const response = await request.get(
		`${BASE_URL}/api/v2/items/${itemId}/links`,
		{
			headers: defaultHeaders,
		},
	);
	expect(response.ok()).toBeTruthy();
	const body = await response.json();
	return body.data;
}

/**
 * Delete a link by id.
 */
export async function deleteLinkViaAPI(
	request: APIRequestContext,
	linkId: number,
) {
	const response = await request.delete(`${BASE_URL}/api/v2/links/${linkId}`, {
		headers: defaultHeaders,
	});
	expect(response.status()).toBe(204);
}

/**
 * List iteration types. The server seeds "Sprint" by default — any newly
 * created iteration needs a type_id, so tests fetch the list and pick one.
 */
export async function listIterationTypesViaAPI(request: APIRequestContext) {
	const response = await request.get(`${BASE_URL}/api/iteration-types`, {
		headers: defaultHeaders,
	});
	expect(response.ok()).toBeTruthy();
	const body = await response.json();
	return (body.data ?? body) as Array<{ id: number; name: string }>;
}

/**
 * Create an iteration via the API. Pass `workspace_id` for a workspace-scoped
 * iteration, or `is_global: true` for a global one (with `workspace_id: null`).
 */
export async function createIterationViaAPI(
	request: APIRequestContext,
	data: {
		name: string;
		start_date: string;
		end_date: string;
		type_id: number;
		workspace_id: number | null;
		is_global?: boolean;
		status?: "planned" | "active" | "completed" | "cancelled";
		description?: string;
	},
) {
	const { is_global: isGlobal, workspace_id: workspaceId, ...rest } = data;
	const isGlobalIteration = isGlobal === true || workspaceId === null;
	const path = isGlobalIteration
		? "/api/v2/iterations"
		: `/api/v2/workspaces/${workspaceId}/iterations`;
	const response = await request.post(`${BASE_URL}${path}`, {
		headers: defaultHeaders,
		data: {
			...rest,
			status: data.status ?? "planned",
		},
	});
	expect(
		response.ok(),
		`create iteration failed (${response.status()}): ${await response.text()}`,
	).toBeTruthy();
	const body = await response.json();
	return body.data;
}

/**
 * List milestone categories. Tests can pick the first (or filter by name) to
 * get a stable `category_id` for milestone creation.
 */
export async function listMilestoneCategoriesViaAPI(
	request: APIRequestContext,
) {
	const response = await request.get(`${BASE_URL}/api/milestone-categories`, {
		headers: defaultHeaders,
	});
	expect(response.ok()).toBeTruthy();
	const body = await response.json();
	return (body.data ?? body) as Array<{
		id: number;
		name: string;
		color?: string;
	}>;
}

/**
 * Create a milestone via the API. Same workspace/global pattern as
 * createIterationViaAPI — `workspace_id` for workspace-scoped, `is_global:true`
 * + `workspace_id: null` for global.
 */
export async function createMilestoneViaAPI(
	request: APIRequestContext,
	data: {
		name: string;
		workspace_id: number | null;
		is_global?: boolean;
		status?: "planning" | "in-progress" | "completed" | "cancelled";
		target_date?: string;
		category_id?: number | null;
		description?: string;
	},
) {
	const { is_global: isGlobal, workspace_id: workspaceId, ...rest } = data;
	const isGlobalMilestone = isGlobal === true || workspaceId === null;
	const path = isGlobalMilestone
		? "/api/v2/milestones"
		: `/api/v2/workspaces/${workspaceId}/milestones`;
	const response = await request.post(`${BASE_URL}${path}`, {
		headers: defaultHeaders,
		data: {
			...rest,
			status: data.status ?? "planning",
		},
	});
	expect(
		response.ok(),
		`create milestone failed (${response.status()}): ${await response.text()}`,
	).toBeTruthy();
	const body = await response.json();
	return body.data;
}

/**
 * Update a single item field. Used by iteration/milestone specs to assign
 * `iteration_id`/`milestone_id` without clicking through the sidebar picker
 * when the UI path is already covered by a dedicated test.
 */
export async function updateItemViaAPI(
	request: APIRequestContext,
	itemId: number,
	data: Record<string, unknown>,
) {
	const response = await request.patch(`${BASE_URL}/api/v2/items/${itemId}`, {
		headers: {
			...defaultHeaders,
			"Content-Type": "application/merge-patch+json",
		},
		data,
	});
	expect(response.ok()).toBeTruthy();
	const body = await response.json();
	return body.data;
}

/**
 * Create a collection via the API. Pass `ql_query` for a raw CQL filter
 * (e.g. `iteration_id = 5`) — the backend evaluates it against the items
 * table. `workspace_id` restricts the collection to one workspace.
 */
export async function createCollectionViaAPI(
	request: APIRequestContext,
	data: {
		name: string;
		ql_query?: string;
		description?: string;
		workspace_id?: number | null;
		is_public?: boolean;
	},
) {
	const response = await request.post(`${BASE_URL}/api/v2/collections`, {
		headers: defaultHeaders,
		data: {
			...data,
			is_public: data.is_public ?? false,
		},
	});
	expect(response.ok()).toBeTruthy();
	const body = await response.json();
	return body.data;
}

/** Minimal theme shape needed to restore global active-theme state. */
export interface ThemeSummary {
	id: number;
	is_active: boolean;
	is_default: boolean;
}

/** List themes through the admin API. */
export async function listThemesViaAPI(
	request: APIRequestContext,
): Promise<ThemeSummary[]> {
	const response = await request.get("/api/themes", {
		headers: defaultHeaders,
	});
	expect(response.ok(), `list themes: ${response.status()}`).toBeTruthy();
	return (await response.json()) as ThemeSummary[];
}

/**
 * Restore the theme that was active before a test changed global theme state.
 * The active theme is global, so a parallel worker may have deleted the
 * captured theme by the time this runs. Fall back to the immutable default
 * theme so the shared environment always ends on a known theme.
 */
export async function restoreActiveTheme(
	request: APIRequestContext,
	original: { id: number } | undefined,
): Promise<void> {
	if (original) {
		const restore = await request.post(`/api/themes/${original.id}/activate`, {
			headers: defaultHeaders,
		});
		if (restore.ok()) return;
	}
	const fallback = (await listThemesViaAPI(request)).find(
		(theme) => theme.is_default,
	);
	expect(fallback, "a default theme exists to restore").toBeDefined();
	const restore = await request.post(`/api/themes/${fallback?.id}/activate`, {
		headers: defaultHeaders,
	});
	expect(
		restore.ok(),
		`restore default theme: ${restore.status()}`,
	).toBeTruthy();
}
