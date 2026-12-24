import type { Page } from "@playwright/test";

/**
 * Resolves when the debounced per-user view-state PATCH completes.
 *
 * View preferences are written through a debounced store, so a reload that
 * follows a settings change immediately can outrun the write. Start this
 * before the action that changes the setting, then await it before navigating
 * or reloading.
 *
 * Pass `bodyContains` when an earlier save may still be in flight: the waiter
 * then only accepts the PATCH whose payload carries that marker, so a stale
 * response cannot resolve it early.
 */
export function preferenceSave(page: Page, bodyContains?: string) {
	return page.waitForResponse((response) => {
		if (!response.url().includes("/api/v2/users/me/preferences")) return false;
		const request = response.request();
		if (request.method() !== "PATCH") return false;
		if (bodyContains === undefined) return true;
		return (request.postData() ?? "").includes(bodyContains);
	});
}
