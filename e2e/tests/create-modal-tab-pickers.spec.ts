import { createWorkspaceViaAPI } from '../fixtures/api-helpers';
import { test as base, expect } from '../fixtures/context-path';
import { generateWorkspace } from '../fixtures/test-data';

const test = base.extend<{ workspaceId: number }>({
  workspaceId: async ({ request }, use) => {
    const workspace = await createWorkspaceViaAPI(request, generateWorkspace('Picker keyboard'));
    try {
      await use(workspace.id);
    } finally {
      const response = await request.delete(`/api/v2/workspaces/${workspace.id}`, {
        headers: { 'Sec-Fetch-Site': 'same-origin' },
      });
      expect(response.status()).toBe(204);
    }
  },
});

/**
 * WI-445 / WI-455: keyboard flow on the create-item modal's Type, Workspace and
 * Parent chips (all `ChipPicker`s whose dropdown is portalled to <body>, outside
 * the modal's DOM subtree but registered with its focus scope).
 *
 *  - WI-445: a closed chip must NOT swallow Tab — Tab moves to the next field.
 *  - WI-455: after SELECTING a value the menu closes; focus must return inside
 *    the modal (to the trigger), so the next Tab continues to the next field
 *    instead of falling onto <body>/the logo behind the modal.
 *
 * Open-menu Tab boundaries are covered by modal-overlay-keyboard.spec.ts.
 */
test.describe('Create-modal picker keyboard flow (WI-445 / WI-455)', () => {
  test.beforeEach(async ({ page, workspaceId }) => {
    // API setup avoids unrelated workspace-editor navigation and owns cleanup.
    await page.goto(`/workspaces/${workspaceId}/backlog`);
    await page.locator('#global-create-button').click();
    const title = page.locator('#work-item-title');
    await expect(title).toBeVisible({ timeout: 5000 });
    // The modal intentionally assigns initial focus after opening. Treat that
    // as readiness so it cannot interrupt the picker journey that follows.
    await expect(title).toBeFocused({ timeout: 5000 });
  });

  // Header order for a work item: type → workspace → parent → close.
  const nextAfterChip: Record<string, string> = {
    'create-type-chip': 'create-workspace-chip',
    'create-workspace-chip': 'create-parent-chip',
    'create-parent-chip': 'create-modal-close',
  };
  const searchableChips = new Set(['create-workspace-chip', 'create-parent-chip']);

  for (const chip of Object.keys(nextAfterChip)) {
    test(`closed ${chip}: Tab moves to the next field (WI-445)`, async ({ page }) => {
      const trigger = page.getByTestId(chip);
      const next = page.getByTestId(nextAfterChip[chip]);
      await trigger.focus();
      await expect(trigger).toBeFocused();

      // The regression: this Tab was swallowed and re-focused the chip.
      await page.keyboard.press('Tab');

      await expect(next).toBeFocused();
    });

    test(`selecting in ${chip}: focus returns to the modal, next Tab stays inside (WI-455)`, async ({
      page,
    }) => {
      const trigger = page.getByTestId(chip);
      const option = page.getByTestId(`${chip}-option`).first();
      const pickerFocusTarget = page.getByTestId(
        searchableChips.has(chip) ? `${chip}-search` : `${chip}-listbox`
      );

      // A user may open the picker with the pointer and continue from the
      // keyboard. Wait for its portalled list to own focus before selecting.
      await trigger.click();

      await expect(option).toBeVisible({ timeout: 5000 });
      await expect(pickerFocusTarget).toBeFocused({ timeout: 5000 });

      // Select the highlighted option. The picker restores focus to its trigger.
      await page.keyboard.press('Enter');
      await expect(option).toBeHidden({ timeout: 5000 });

      // The WI-455 invariant: after selecting, focus is back inside the modal
      // (not on <body>/the logo behind it).
      await expect(trigger).toBeFocused();

      // ...and the next Tab keeps focus inside the modal rather than escaping.
      await page.keyboard.press('Tab');
      await expect(page.getByTestId(nextAfterChip[chip])).toBeFocused();
    });
  }
});
