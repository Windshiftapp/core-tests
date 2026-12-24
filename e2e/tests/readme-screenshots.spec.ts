import { createArabicSession } from "../fixtures/arabic-session";
import { expect, test, type Page } from "../fixtures/context-path";
import { seedReadmeDemoOnce, type ReadmeDemoState } from "../helpers/readme-demo-seed";
import { shot } from "../helpers/screenshot";

/**
 * README screenshot captures.
 *
 * Seeds a rich demo dataset through the API (helpers/readme-demo-seed.ts),
 * then visits the surfaces the README showcases and saves named captures via
 * the shared `shot()` helper. Opt-in only so the demo seeding and full-page
 * navigation stay out of the regular browser suite; run with:
 *
 *   README_SCREENSHOTS=1 E2E_SCREENSHOTS=1 \
 *     ../core-tests/run-e2e.sh tests/readme-screenshots.spec.ts
 *   bash ../core-tests/scripts/frame-readme-screenshots.sh
 *
 * PNGs land in e2e/screenshots/readme-screenshots/. The app follows the OS
 * color scheme by default, so Playwright's colorScheme emulation produces the
 * light/dark variants. Use 1440px @2x with heights chosen to fit whole rows.
 *
 * Workspace shots require access to Unsplash for the Liquid Colors preset.
 * Framing uses ImageMagick and cwebp to update the README assets in core.
 */

const enabled = process.env.README_SCREENSHOTS === "1";
const THEMES = ["light", "dark"] as const;

test.skip(!enabled, "Set README_SCREENSHOTS=1 to regenerate README screenshots.");

test.use({
	viewport: { width: 1440, height: 900 },
	deviceScaleFactor: 2,
});

test.describe("README screenshots", () => {
	let state: ReadmeDemoState;

	test.beforeAll(async ({ request }) => {
		state = await seedReadmeDemoOnce(request);
	});

	for (const theme of THEMES) {
		test.describe(`${theme} theme`, () => {
			test.use({ colorScheme: theme });

			async function capture(page: Page, name: string, workspaceBackground = true) {
				await expect.poll(() => page.evaluate(() => document.documentElement.dataset.colorMode)).toBe(theme);
				if (workspaceBackground) {
					const background = page.getByTestId("main-content-background");
					await expect.poll(() => background.evaluate(
						(el) => getComputedStyle(el).backgroundImage,
					)).toContain(state.backgroundImageUrl);
					await page.evaluate(async (url) => {
						const image = new Image();
						image.src = url;
						await image.decode();
					}, state.backgroundImageUrl);
				}
				await page.mouse.move(0, 0);
				await page.evaluate(async () => { await document.fonts.ready; });
				await shot(page, `${name}-${theme}`);
			}

			test("board", async ({ page }) => {
				await page.setViewportSize({ width: 1440, height: 916 });
				await page.goto(`/workspaces/${state.cloudWorkspaceId}/board`);
				await expect(page.getByTestId(`board-item-${state.featuredItemId}`)).toBeAttached();
				await capture(page, "board");
			});

			test("backlog", async ({ page }) => {
				await page.setViewportSize({ width: 1440, height: 834 });
				await page.goto(`/workspaces/${state.cloudWorkspaceId}/backlog`);
				await expect(page.getByTestId("backlog-item").first()).toBeVisible();
				await capture(page, "backlog");
			});

			test("hierarchy tree", async ({ page }) => {
				await page.setViewportSize({ width: 1440, height: 880 });
				await page.goto(`/workspaces/${state.cloudWorkspaceId}/tree`);
				await expect(page.getByTestId(`tree-row-${state.storyId}`)).toBeVisible();
				await page.getByTestId("collection-hide-completed").click();
				await page.getByTestId(`tree-expand-${state.storyId}`).click();
				await expect(page.getByTestId(`tree-row-${state.completedSubtaskId}`)).toBeVisible();
				await capture(page, "tree");
			});

			test("roadmap", async ({ page }) => {
				await page.goto(`/workspaces/${state.cloudWorkspaceId}/roadmap`);
				await page.getByTestId("roadmap-zoom-week").click();
				const bar = page.getByTestId(`roadmap-bar-${state.storyId}`);
				await expect(bar).toBeVisible();
				await bar.evaluate((el) => el.scrollIntoView({ block: "nearest", inline: "center" }));
				await capture(page, "roadmap");
			});

			test("analytics", async ({ page }) => {
				await page.goto(`/workspaces/${state.cloudWorkspaceId}/analytics`);
				await expect(page.getByTestId("analytics-throughput-header")).toBeVisible();
				await page.waitForLoadState("networkidle", { timeout: 2000 }).catch(() => {});
				await shot(page, `analytics-${theme}`);
			});

			test("milestone detail", async ({ page }) => {
				await page.setViewportSize({ width: 1440, height: 876 });
				await page.goto(`/milestones/${state.milestoneId}`);
				await expect(page.getByTestId("milestone-overview")).toContainText("CLOUD-");
				await capture(page, "milestone", false);
			});

			test("knowledge page", async ({ page }) => {
				await page.goto(`/workspaces/${state.cloudWorkspaceId}/pages/${state.pageId}`);
				await expect(page.getByTestId("page-canvas")).toBeVisible();
				await page.waitForLoadState("networkidle", { timeout: 2000 }).catch(() => {});
				await shot(page, `pages-${theme}`);
			});

			test("test run", async ({ page }) => {
				await page.setViewportSize({ width: 1440, height: 760 });
				await page.goto(`/workspaces/${state.cloudWorkspaceId}/tests/runs/${state.testRunId}`);
				await expect(page.getByTestId(/^test-run-result-\d+$/)).toHaveCount(4);
				await capture(page, "test-run");
			});

			test("test reports", async ({ page }) => {
				await page.goto(`/workspaces/${state.cloudWorkspaceId}/tests/reports`);
				await expect(page.getByTestId("test-reports")).toBeVisible();
				await page.waitForLoadState("networkidle", { timeout: 2000 }).catch(() => {});
				await shot(page, `test-reports-${theme}`);
			});

			test("work item detail", async ({ page }) => {
				await page.setViewportSize({ width: 1440, height: 958 });
				await page.goto(`/workspaces/${state.cloudWorkspaceId}/board`);
				await page.getByTestId(`board-item-${state.featuredItemId}`).click();
				await expect(page.getByTestId("comment-item")).toHaveCount(2);
				await capture(page, "item-detail");
			});

			test("Arabic work item", async ({ browser, request }) => {
				const { page, context } = await createArabicSession(request, browser, state.arabicWorkspaceId, "Readme");
				try {
					await page.goto(`/workspaces/${state.arabicWorkspaceId}/board`);
					await page.getByTestId(`board-item-${state.arabicItemId}`).click();
					await expect(page.getByTestId("item-detail-ready")).toContainText("معايير القبول");
					await expect.poll(() => page.evaluate(() => document.documentElement.dir)).toBe("rtl");
					await capture(page, "rtl-ar");
				} finally {
					await context.close();
				}
			});
		});
	}
});
