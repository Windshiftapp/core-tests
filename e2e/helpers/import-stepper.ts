import type { Locator } from "@playwright/test";
import { expect } from "../fixtures/context-path";

export async function expectImportStepsVisible(mapping: Locator) {
	await expect(mapping).toBeVisible();
	const layout = await mapping.evaluate((element) => {
		let content: Element | null = element;
		while (content && getComputedStyle(content).overflowY !== "auto") {
			content = content.parentElement;
		}
		const steps = content?.previousElementSibling;
		if (!content || !steps) throw new Error("Missing import wizard layout");
		return {
			formOverflow: content.scrollHeight - content.clientHeight,
			clippedSteps: steps.scrollHeight - steps.clientHeight,
		};
	});
	expect(layout.formOverflow).toBeGreaterThan(0);
	expect(layout.clippedSteps).toBe(0);
}
