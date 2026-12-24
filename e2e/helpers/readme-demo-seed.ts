import fs from "node:fs";
import path from "node:path";
import { createUserViaAPI } from "../fixtures/api-helpers";
import { request as playwrightRequest, type APIRequestContext } from "../fixtures/context-path";
import { assignWorkspaceRole } from "../fixtures/role-sessions";
import { resolveCoreDir } from "./core-path.mjs";

/**
 * Seeds a rich, realistic demo dataset through the production HTTP API for
 * documentation screenshots (README and marketing captures). Unlike the
 * shared test fixtures, this favors visual density — deep hierarchies,
 * realistic titles, planning objects, knowledge pages, and test management —
 * over the minimal state most specs need.
 *
 * Deterministic via a fixed PRNG seed so re-runs produce comparable data.
 */

interface Req {
	get(url: string): Promise<unknown>;
	post(url: string, data?: unknown): Promise<unknown>;
	patch(url: string, data: unknown): Promise<unknown>;
	put(url: string, data: unknown): Promise<unknown>;
}

/** Wrap Playwright's APIRequestContext with unwrapped `{data}` bodies. */
function api(request: APIRequestContext): Req {
	const headers = { "Sec-Fetch-Site": "same-origin" };
	const mergeHeaders = { ...headers, "Content-Type": "application/merge-patch+json" };
	async function unwrap(promise: Promise<any>): Promise<any> {
		const res = await promise;
		const body = await res.json().catch(() => undefined);
		if (res.ok() === false) {
			throw new Error(`${res.status()} ${res.url()}: ${JSON.stringify(body).slice(0, 300)}`);
		}
		return body && typeof body === "object" && "data" in body ? body.data : body;
	}
	return {
		get: (url) => unwrap(request.get(url, { headers })),
		post: (url, data) => unwrap(request.post(url, { headers, data })),
		patch: (url, data) => unwrap(request.patch(url, { headers: mergeHeaders, data })),
		put: (url, data) => unwrap(request.put(url, { headers, data })),
	};
}

// ─── deterministic PRNG ──────────────────────────────────────────────────────

function mulberry32(seed: number) {
	let s = seed | 0;
	return () => {
		s = (s + 0x6d2b79d5) | 0;
		let t = Math.imul(s ^ (s >>> 15), 1 | s);
		t = (t + Math.imul(t ^ (t >>> 7), 61 | t)) ^ t;
		return ((t ^ (t >>> 14)) >>> 0) / 4294967296;
	};
}

const rng = mulberry32(20260921);
const pick = <T>(arr: T[]): T => arr[Math.floor(rng() * arr.length)];
const int = (min: number, max: number) => min + Math.floor(rng() * (max - min + 1));

function isoDaysFromNow(days: number): string {
	const d = new Date();
	d.setDate(d.getDate() + days);
	return d.toISOString();
}

function dateOnly(days: number): string {
	return isoDaysFromNow(days).slice(0, 10);
}

// ─── content pools ───────────────────────────────────────────────────────────

const CLOUD = {
	domain: ["Kubernetes", "Terraform", "AWS", "GCP", "Azure", "Docker", "Helm", "Istio", "Prometheus", "Grafana"],
	nouns: ["cluster", "node pool", "pod", "service mesh", "load balancer", "VPC", "subnet", "firewall rule", "IAM policy", "certificate", "autoscaler", "object store"],
	prefixes: ["Infrastructure", "Platform", "Networking", "Observability", "Security", "Cost Optimization", "Disaster Recovery"],
};

const ECOM = {
	domain: ["Stripe", "Elasticsearch", "Redis", "CDN", "recommendation engine", "inventory API"],
	nouns: ["checkout flow", "product catalog", "shopping cart", "payment gateway", "order pipeline", "shipping integration", "coupon engine", "storefront"],
	prefixes: ["Checkout", "Catalog", "Payments", "Orders", "Search", "Fulfillment"],
};

const VERBS = ["Implement", "Design", "Build", "Migrate", "Automate", "Harden", "Scale", "Refactor", "Standardize", "Provision"];
const ADJ = ["scalable", "fault-tolerant", "multi-region", "zero-downtime", "cost-efficient", "observable"];

function epicTitle(ws: typeof CLOUD): string {
	return `${pick(ws.prefixes)}: ${pick(VERBS)} ${pick(ws.nouns)}s`;
}
function storyTitle(ws: typeof CLOUD): string {
	if (rng() < 0.35) return `${pick(VERBS)} ${pick(ws.domain)} ${pick(ws.nouns)}`;
	return `${pick(VERBS)} ${pick(ADJ)} ${pick(ws.nouns)}`;
}
function subtaskTitle(ws: typeof CLOUD): string {
	return `${pick(["Write tests for", "Document", "Review", "Deploy", "Benchmark", "Configure"])} ${pick(ws.nouns)}`;
}

function description(ws: typeof CLOUD): string {
	const noun = pick(ws.nouns);
	const domain = pick(ws.domain);
	return [
		"## Context",
		`The current ${noun} setup limits how quickly the platform team can ship ${domain} changes. `,
		pick([
			"Production metrics over the last quarter show degraded p99 latency during peak traffic.",
			"Two recent incidents traced back to the same missing failover path.",
			"The quarterly architecture review flagged this area for modernization.",
		]),
		"\n## Approach",
		`- Introduce a staged rollout with automated rollback for ${noun} changes\n- Wire ${domain} telemetry into the shared observability stack\n- Codify the configuration in reviewable infrastructure-as-code`,
		"\n## Acceptance criteria",
		"- No sustained error-rate increase during rollout windows\n- Runbook updated and exercised in a game day",
	].join("\n");
}

const USERS = [
	{ email: "oliver.chen@demo.com", username: "oliverch", password: "oliverch", first_name: "Oliver", last_name: "Chen" },
	{ email: "maya.patel@demo.com", username: "mayap", password: "mayap", first_name: "Maya", last_name: "Patel" },
	{ email: "lucas.silva@demo.com", username: "lucass", password: "lucass", first_name: "Lucas", last_name: "Silva" },
	{ email: "emma.mueller@demo.com", username: "emmam", password: "emmam", first_name: "Emma", last_name: "Müller" },
	{ email: "yuki.tanaka@demo.com", username: "yukit", password: "yukit", first_name: "Yuki", last_name: "Tanaka" },
	{ email: "sofia.rossi@demo.com", username: "sofiar", password: "sofiar", first_name: "Sofia", last_name: "Russo" },
];

const TYPE = { epic: 2, story: 3, task: 4, bug: 5, subtask: 6 };
const STATUS = { open: 1, progress: 2, done: 3 };
const PRIORITY = { critical: 1, high: 2, medium: 3, low: 4 };

function rollStatus(): number {
	const r = rng();
	if (r < 0.3) return STATUS.open;
	if (r < 0.58) return STATUS.progress;
	return STATUS.done;
}
function rollPriority(): number {
	const r = rng();
	if (r < 0.05) return PRIORITY.critical;
	if (r < 0.35) return PRIORITY.high;
	if (r < 0.85) return PRIORITY.medium;
	return PRIORITY.low;
}

export interface ReadmeDemoState {
	cloudWorkspaceId: number;
	arabicWorkspaceId: number;
	arabicItemId: number;
	backgroundImageUrl: string;
	storyId: number;
	completedSubtaskId: number;
	milestoneId: number;
	pageId: number;
	testRunId: number;
	featuredItemId: number;
}

/**
 * Seed exactly once per Playwright run and share the resulting state across
 * parallel workers: the first worker to claim the lock file performs the
 * seeding and writes a marker JSON; the rest poll for the marker and reuse
 * the recorded ids.
 */
export async function seedReadmeDemoOnce(request: APIRequestContext): Promise<ReadmeDemoState> {
	const dir = path.join(
		process.env.E2E_OUTPUT_DIR ?? "test-results",
		"readme-seed-shared",
	);
	fs.mkdirSync(dir, { recursive: true });
	const lockPath = path.join(dir, "lock");
	const markerPath = path.join(dir, "state.json");

	let lockHandle: number;
	try {
		lockHandle = fs.openSync(lockPath, "wx");
	} catch {
		// Another worker is seeding — wait for the marker.
		const deadline = Date.now() + 5 * 60 * 1000;
		while (Date.now() < deadline) {
			if (fs.existsSync(markerPath)) {
				return JSON.parse(fs.readFileSync(markerPath, "utf8")) as ReadmeDemoState;
			}
			await new Promise((r) => setTimeout(r, 1000));
		}
		throw new Error("readme-demo-seed: timed out waiting for the seeding worker");
	}
	try {
		const state = await seedReadmeDemo(request);
		fs.writeFileSync(markerPath, JSON.stringify(state));
		return state;
	} catch (err) {
		// Release the lock so a retry could run; surface the failure.
		fs.closeSync(lockHandle);
		fs.rmSync(lockPath, { force: true });
		throw err;
	} finally {
		try {
			fs.closeSync(lockHandle);
		} catch {
			/* already closed on the error path */
		}
	}
}

export async function seedReadmeDemo(request: APIRequestContext): Promise<ReadmeDemoState> {
	const apir = api(request);

	// ─── users ─────────────────────────────────────────────────────────
	const userIds: number[] = [];
	for (const { password, ...profile } of USERS) {
		const user = await createUserViaAPI(request, { ...profile, password_hash: password });
		userIds.push(user.id);
	}
	const assignee = () => (rng() < 0.85 ? pick(userIds) : undefined);

	// ─── workspaces ────────────────────────────────────────────────────
	const cloud = (await apir.post("/api/v2/workspaces", {
		name: "Cloud Infrastructure",
		key: "CLOUD",
		description: "Cloud platform engineering, infrastructure automation, and reliability",
	})) as { id: number };
	const ecom = (await apir.post("/api/v2/workspaces", {
		name: "E-Commerce Platform",
		key: "ECOM",
		description: "Online marketplace, shopping cart, payments, and order management",
	})) as { id: number };
	const arabic = (await apir.post("/api/v2/workspaces", {
		name: "فريق المنصة",
		key: "APP",
	})) as { id: number };
	const { getPresetById } = await import(
		path.join(resolveCoreDir(), "frontend/src/lib/utils/backgroundImages.js")
	);
	const liquidColors = getPresetById("abstract-5");
	const backgroundImageUrl = liquidColors.url;
	for (const workspace of [cloud, arabic]) {
		await apir.put(`/api/workspaces/${workspace.id}/homepage/layout`, {
			sections: [],
			widgets: [],
			gradient: 0,
			applyToAllViews: true,
			backgroundImageUrl,
		});
	}
	const arabicItem = (await apir.post("/api/v2/items", {
		workspace_id: arabic.id,
		title: "إضافة ملخص أسبوعي للإشعارات",
		description: [
			"## الهدف",
			"نريد أن يتمكن كل عضو في الفريق من متابعة أهم التغييرات دون الحاجة إلى قراءة كل إشعار على حدة.",
			"## معايير القبول",
			"- عرض المهام الجديدة والتعليقات التي ذُكر فيها المستخدم",
			"- تجميع التحديثات حسب مساحة العمل",
			"- السماح للمستخدم باختيار يوم الإرسال ووقته",
			"## ملاحظات التصميم",
			"يتضمن كل تحديث رابطًا مباشرًا إلى المهمة، مع إظهار اسم المسؤول وحالة العمل.",
		].join("\n"),
		item_type_id: TYPE.story,
		status_id: STATUS.progress,
		priority_id: PRIORITY.high,
		start_date: isoDaysFromNow(-2),
		due_date: isoDaysFromNow(8),
	})) as { id: number };

	// ─── planning objects (CLOUD) ──────────────────────────────────────
	const alpha = (await apir.post(`/api/v2/workspaces/${cloud.id}/milestones`, {
		name: "Edge Platform 2.0",
		description: "Roll out regional failover and traffic monitoring for the public API.",
		target_date: dateOnly(21),
		status: "in-progress",
	})) as { id: number };
	await apir.post(`/api/v2/workspaces/${cloud.id}/milestones`, {
		name: "CLOUD Beta Release",
		description: "Beta release milestone for Cloud Infrastructure",
		target_date: dateOnly(63),
		status: "planning",
	});
	const sprint14 = (await apir.post(`/api/v2/workspaces/${cloud.id}/iterations`, {
		name: "Sprint 14",
		description: "Current sprint",
		start_date: dateOnly(-3),
		end_date: dateOnly(11),
		status: "active",
	})) as { id: number };
	const sprint15 = (await apir.post(`/api/v2/workspaces/${cloud.id}/iterations`, {
		name: "Sprint 15",
		description: "Next sprint",
		start_date: dateOnly(11),
		end_date: dateOnly(25),
		status: "planned",
	})) as { id: number };

	// ─── work items ────────────────────────────────────────────────────
	async function createItem(workspaceId: number, ws: typeof CLOUD, payload: Record<string, unknown>): Promise<number> {
		const item = (await apir.post("/api/v2/items", {
			workspace_id: workspaceId,
			description: description(ws),
			priority_id: rollPriority(),
			assignee_id: assignee(),
			...payload,
		})) as { id: number };
		return item.id;
	}

	async function createHierarchy(workspaceId: number, ws: typeof CLOUD, epicCount: number, planning: boolean): Promise<void> {
		for (let e = 0; e < epicCount; e++) {
			const inMilestone = planning && rng() < 0.45;
			const epicStart = int(-16, -2);
			const epicEnd = epicStart + int(28, 55);
			const epicId = await createItem(workspaceId, ws, {
				title: epicTitle(ws),
				item_type_id: TYPE.epic,
				status_id: rollStatus(),
				milestone_ids: inMilestone ? [alpha.id] : undefined,
				start_date: isoDaysFromNow(epicStart),
				due_date: isoDaysFromNow(epicEnd),
			});
			const storyCount = int(4, 6);
			for (let s = 0; s < storyCount; s++) {
				const storyInMilestone = inMilestone && rng() < 0.5;
				let status = rollStatus();
				if (storyInMilestone) status = rng() < 0.5 ? STATUS.done : STATUS.progress;
				const start = int(epicStart, Math.max(epicStart, epicEnd - 10));
				const end = Math.min(start + int(8, 25), epicEnd);
				const storyId = await createItem(workspaceId, ws, {
					title: storyTitle(ws),
					parent_id: epicId,
					item_type_id: TYPE.story,
					status_id: status,
					iteration_id: planning && rng() < 0.5 ? sprint14.id : undefined,
					milestone_ids: storyInMilestone ? [alpha.id] : undefined,
					start_date: isoDaysFromNow(start),
					due_date: isoDaysFromNow(end),
				});
				if (rng() < 0.45) {
					const subtasks = int(2, 3);
					for (let t = 0; t < subtasks; t++) {
						await createItem(workspaceId, ws, {
							title: subtaskTitle(ws),
							parent_id: storyId,
							item_type_id: TYPE.subtask,
							status_id: rollStatus(),
							start_date: isoDaysFromNow(start),
							due_date: isoDaysFromNow(Math.min(end, start + int(3, 12))),
						});
					}
				}
			}
		}
		for (let b = 0; b < 6; b++) {
			await createItem(workspaceId, ws, {
				title: rng() < 0.5 ? `${pick(["Fix", "Resolve", "Patch"])} ${pick(ws.nouns)} ${pick(["regression", "flap", "leak", "timeout", "drift"])}` : `${pick(VERBS)} ${pick(ws.nouns)}`,
				item_type_id: rng() < 0.6 ? TYPE.bug : TYPE.task,
				status_id: rollStatus(),
			});
		}
	}

	const { open, progress, done } = STATUS;
	const { epic, story, subtask, bug } = TYPE;
	const { high, medium, low, critical } = PRIORITY;
	const release: [title: string, type: number, status: number, priority: number, start: number, end: number][] = [
		["Regional failover", epic, progress, high, -7, 15],
		["Route traffic by region", story, progress, high, -4, 7],
		["Check replica health", subtask, done, medium, -4, -1],
		["Test DNS propagation", subtask, progress, medium, -1, 4],
		["Simulate a zone outage", subtask, open, high, 4, 7],
		["Drain idle connections", story, open, medium, 2, 10],
		["Provision standby nodes", story, done, high, -7, -5],
		["Automate failback", story, open, medium, 7, 11],
		["Traffic monitoring", epic, progress, medium, -6, 18],
		["Chart latency by region", story, progress, medium, -3, 5],
		["Track dropped requests", story, open, high, 2, 9],
		["Add synthetic probes", story, done, medium, -6, -2],
		["Tune alert thresholds", story, open, low, 7, 11],
		["Publish the on-call guide", story, open, medium, 11, 18],
		["Certificate rotation", epic, progress, high, -5, 20],
		["Audit expiring certificates", story, done, high, -5, -3],
		["Automate key renewal", story, progress, medium, -3, 8],
		["Fix TLS handshake timeout", bug, open, critical, 1, 6],
		["Verify the trust chain", story, done, medium, -5, -2],
		["Test rollback in staging", story, open, medium, 11, 17],
		["Retire the old keys", story, open, low, 17, 20],
	];
	let epicId: number | undefined;
	let storyId: number | undefined;
	const releaseIds = new Map<string, number>();
	for (const [index, [title, type, status, priority, start, end]] of release.entries()) {
		const { id } = (await apir.post("/api/v2/items", {
			workspace_id: cloud.id,
			title,
			item_type_id: type,
			parent_id: type === epic ? undefined : type === story ? epicId : storyId,
			status_id: status,
			priority_id: priority,
			assignee_id: userIds[index % userIds.length],
			milestone_ids: [alpha.id],
			iteration_id: type === epic ? undefined : start < 11 ? sprint14.id : sprint15.id,
			start_date: isoDaysFromNow(start),
			due_date: isoDaysFromNow(end),
		})) as { id: number };
		releaseIds.set(title, id);
		if (type === epic) epicId = id;
		if (type === story) storyId = id;
	}
	await createHierarchy(ecom.id, ECOM, 6, false);

	// ─── featured item with discussion ─────────────────────────────────
	async function editor(index: number) {
		const user = USERS[index];
		await assignWorkspaceRole(request, userIds[index], cloud.id, "Editor");
		const session = await playwrightRequest.newContext({ baseURL: process.env.BASE_URL });
		await api(session).post("/api/auth/login", {
			email_or_username: user.username,
			password: user.password,
		});
		return session;
	}
	await using oliver = await editor(0);
	await using maya = await editor(1);
	const featured = (await api(maya).post("/api/v2/items", {
		workspace_id: cloud.id,
		title: "Design regional failover for the edge load balancers",
		parent_id: releaseIds.get("Regional failover"),
		description: [
			"The last outage in `us-east-1` took the public API offline for 23 minutes. Route traffic to `eu-west-1` when the primary region fails its health checks.",
			"## Acceptance criteria",
			"- Send new requests to the standby region within 30 seconds.",
			"- Let active connections finish before draining the primary pool.",
			"- Verify the switch from three regions during the weekly drill.",
		].join("\n"),
		item_type_id: TYPE.story,
		status_id: STATUS.progress,
		priority_id: PRIORITY.high,
		assignee_id: userIds[0],
		milestone_ids: [alpha.id],
		iteration_id: sprint14.id,
		start_date: isoDaysFromNow(-3),
		due_date: isoDaysFromNow(9),
	})) as { id: number };
	const thread = `/api/v2/items/${featured.id}/comments`;
	await api(oliver).post(thread, { content: "The first staging run switched traffic in 18 seconds. Can we reuse the storage team’s probes for the next drill?" });
	await api(maya).post(thread, { content: "Yes, they already cover all three regions. I’ll add the results to the latency dashboard." });

	// ─── knowledge pages ───────────────────────────────────────────────
	const home = (await apir.post(`/api/v2/workspaces/${cloud.id}/pages`, {
		title: "Platform Engineering Handbook",
		is_home: true,
		content: [
			"# Platform Engineering Handbook",
			"",
			"Everything the platform team needs to design, ship, and operate cloud infrastructure safely.",
			"",
			"## On-call",
			"",
			"Follow the incident response checklist in **Runbooks → Incident Response** before paging anyone.",
			"",
			"## Change management",
			"",
			"All production changes require a reviewed pull request and a staged rollout.",
		].join("\n"),
	})) as { id: number };
	await apir.post(`/api/v2/workspaces/${cloud.id}/pages`, {
		title: "Incident Response",
		parent_id: home.id,
		content: [
			"# Incident Response",
			"",
			"1. Acknowledge the page in under 5 minutes.",
			"2. Open a channel and assign an incident commander.",
			"3. Post status updates every 30 minutes.",
			"",
			"| Severity | Definition | Response |",
			"| --- | --- | --- |",
			"| SEV1 | Customer-impacting outage | Page on-call + IC immediately |",
			"| SEV2 | Degraded service | Respond within 1 hour |",
			"| SEV3 | Minor issue | Next business day |",
		].join("\n"),
	});
	await apir.post(`/api/v2/workspaces/${cloud.id}/pages`, {
		title: "Terraform Style Guide",
		parent_id: home.id,
		content: [
			"# Terraform Style Guide",
			"",
			"- One resource per logical service; modules for anything reused twice.",
			"- Pin provider versions; never use `latest`.",
			"- Every module ships with examples and a README.",
		].join("\n"),
	});

	// ─── test management ───────────────────────────────────────────────
	const folder = (await apir.post(`/api/v2/workspaces/${cloud.id}/test-folders`, {
		name: "Load Balancer Release",
		description: "Regression coverage for the Edge Platform 2.0 rollout",
	})) as { id: number };
	const caseDefs = [
		{
			title: "Verify TLS termination under sustained load",
			preconditions: "Staging cluster with canary weight 100%",
			steps: [
				{ action: "Route 5k rps through the load balancer for 30 minutes", data: "k6 scenario: sustained-tls", expected: "p99 latency stays under 180ms" },
				{ action: "Rotate the leaf certificate mid-run", data: "cert-rotator --now", expected: "Zero connection errors during rotation" },
			],
		},
		{
			title: "Failover to secondary region drains connections gracefully",
			preconditions: "Both regions healthy, replication lag under 2s",
			steps: [
				{ action: "Trigger regional failover", data: "--failover secondary", expected: "Active connections drained within 30s" },
				{ action: "Verify session stickiness after failover", data: "", expected: "No more than 0.1% of sessions lost" },
			],
		},
		{
			title: "Health checks remove unhealthy backends within threshold",
			preconditions: "Three healthy backends registered",
			steps: [
				{ action: "Kill one backend process", data: "pkill -f backend-node", expected: "Health check flips to unhealthy within 10s" },
				{ action: "Observe traffic shift", data: "", expected: "Traffic redistributed with no 5xx spike" },
			],
		},
		{
			title: "IAM policy changes apply without restart",
			preconditions: "Admin credentials available",
			steps: [{ action: "Update IAM policy binding", data: "policy.json v2", expected: "New permissions effective within 60s" }],
		},
	];
	for (const def of caseDefs) {
		const tc = (await apir.post(`/api/v2/workspaces/${cloud.id}/test-cases`, {
			title: def.title,
			preconditions: def.preconditions,
			priority: "high",
			status: "active",
			estimated_duration: 15,
			folder_id: folder.id,
		})) as { id: number };
		for (const step of def.steps) {
			await apir.post(`/api/v2/workspaces/${cloud.id}/test-cases/${tc.id}/steps`, step);
		}
	}
	const plan = (await apir.post(`/api/v2/workspaces/${cloud.id}/test-plans`, {
		name: "Edge Platform Regression",
		description: "Full regression pass for the load balancer release",
	})) as { id: number };
	const allCases = (await apir.get(`/api/v2/workspaces/${cloud.id}/test-cases?all=true&page_size=100`)) as Array<{ id: number }>;
	for (const tc of allCases) {
		await apir.post(`/api/v2/workspaces/${cloud.id}/test-plans/${plan.id}/test-cases`, { test_case_id: tc.id });
	}
	const template = (await apir.post(`/api/v2/workspaces/${cloud.id}/test-run-templates`, {
		name: "Standard Regression Template",
		description: "Executes every case in the regression plan",
		plan_id: plan.id,
	})) as { id: number };
	const run = (await apir.post(`/api/v2/workspaces/${cloud.id}/test-runs`, {
		name: "Edge Platform 2.0 — Regression tests",
		template_id: template.id,
		plan_id: plan.id,
		assignee_id: userIds[0],
	})) as { id: number };
	const runPath = `/api/v2/workspaces/${cloud.id}/test-runs/${run.id}`;
	const results = (await apir.get(`${runPath}/results`)) as Array<{ id: number; test_case_id: number }>;
	const { test_cases } = (await apir.get(`${runPath}/detail`)) as {
		test_cases: Array<{ id: number; title: string; test_steps: Array<{ id: number }> }>;
	};
	for (const result of results) {
		const testCase = test_cases.find((tc) => tc.id === result.test_case_id)!;
		const failed = testCase.title === caseDefs[0].title;
		await apir.patch(`${runPath}/results/${result.id}`, {
			status: failed ? "failed" : "passed",
			actual_result: failed ? "TLS handshakes timed out during certificate rotation." : "Matches expected behavior",
		});
		for (const [index, step] of testCase.test_steps.entries()) {
			await apir.patch(`${runPath}/steps/${step.id}`, {
				status: failed && index === 1 ? "failed" : "passed",
			});
		}
	}
	// The run detail view only renders recorded results once the run is ended.
	await apir.post(`/api/v2/workspaces/${cloud.id}/test-runs/${run.id}/end`);

	// ─── roadmap: render start→due-date bars instead of markers ──────
	await apir.put(`/api/v2/workspaces/${cloud.id}/board-configuration`, {
		card_fields: ["priority", "due_date"].map((field_identifier, display_order) => ({
			field_identifier, field_type: "system", display_order,
		})),
		roadmap_config: {
			start_field_id: "start_date",
			end_field_id: "due_date",
			dependency_link_type_id: null,
		},
	});

	return {
		cloudWorkspaceId: cloud.id,
		arabicWorkspaceId: arabic.id,
		arabicItemId: arabicItem.id,
		backgroundImageUrl,
		storyId: releaseIds.get("Route traffic by region")!,
		completedSubtaskId: releaseIds.get("Check replica health")!,
		milestoneId: alpha.id,
		pageId: home.id,
		testRunId: run.id,
		featuredItemId: featured.id,
	};
}
