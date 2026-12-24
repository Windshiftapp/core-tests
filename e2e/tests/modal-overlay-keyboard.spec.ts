import { expect, test } from '../fixtures/context-path';
import { modalPreview } from '../helpers/modal-preview';

let preview: Awaited<ReturnType<typeof modalPreview>>;
test.use({ storageState: { cookies: [], origins: [] } });
test.beforeAll(async () => {
  preview = await modalPreview();
});
test.afterAll(async () => {
  await preview?.close();
});
test.beforeEach(async ({ page }) => {
  await page.goto(preview.url);
  await page.getByTestId('open').click();
  await expect(page.getByTestId('first')).toBeFocused();
});

test('Tab wraps fixed controls and restores focus after Escape', async ({ page }) => {
  await expect(page.getByTestId('parent')).toHaveAccessibleName('Parent dialog');
  await expect
    .poll(() => page.getByTestId('background').evaluate((el) => el.closest('[inert]') !== null))
    .toBe(true);
  await page.getByTestId('background-next').evaluate((el) => el.focus());
  await expect(page.getByTestId('first')).toBeFocused();
  await page.getByTestId('last').focus();
  await page.keyboard.press('Tab');
  await expect(page.getByTestId('first')).toBeFocused();
  await page.keyboard.press('Shift+Tab');
  await expect(page.getByTestId('last')).toBeFocused();
  await page.keyboard.press('Escape');
  await expect(page.getByTestId('open')).toBeFocused();
  await expect(page.getByTestId('background')).toHaveAttribute('aria-hidden', 'false');
  await expect(page.getByTestId('background')).not.toHaveAttribute('inert');
});

for (const empty of [false, true]) {
  test(`Select Tab/Shift+Tab returns through its trigger, empty=${empty}`, async ({ page }) => {
    if (empty) await page.getByTestId('toggle-empty').click();
    await page.locator('#flow-select').click();
    await expect(page.getByTestId('flow-select-listbox')).toBeFocused();
    await page.keyboard.press('Tab');
    await expect(page.getByTestId('combo')).toBeFocused();
    await page.locator('#flow-select').click();
    await expect(page.getByTestId('flow-select-listbox')).toBeFocused();
    await page.keyboard.press('Shift+Tab');
    await expect(page.getByTestId('first')).toBeFocused();
  });
  test(`combobox Tab remains inside dialog, empty=${empty}`, async ({ page }) => {
    if (empty) await page.getByTestId('toggle-empty').click();
    await page.getByTestId('combo').click();
    await expect(page.getByTestId('combo-menu')).toBeVisible();
    await page.keyboard.press('Shift+Tab');
    await expect(page.locator('#flow-select')).toBeFocused();
    await page.getByTestId('combo').click();
    await page.keyboard.press('Tab');
    await expect(page.getByTestId('popup-combobox')).toBeFocused();
  });
}

test('owned popup footer is reachable and Escape closes only the popup', async ({ page }) => {
  await page.getByTestId('popup-trigger').click();
  await expect(page.getByTestId('popup-search')).toBeFocused();
  await page.keyboard.press('Tab');
  await expect(page.getByTestId('popup-footer')).toBeFocused();
  await page.keyboard.press('Escape');
  await expect(page.getByTestId('popup-menu')).toBeHidden();
  await expect(page.getByTestId('parent')).toBeVisible();
  await page.getByTestId('popup-trigger').click();
  await expect(page.getByTestId('popup-search')).toBeFocused();
  await page.keyboard.press('Tab');
  await page.keyboard.press('Tab');
  await expect(page.getByTestId('date')).toBeFocused();
});

test('nested confirmation owns Escape and resumes its parent', async ({ page }) => {
  await page.getByTestId('child-trigger').click();
  await expect(page.getByTestId('child-modal')).toHaveAccessibleName('Child confirmation');
  await expect(page.getByTestId('parent')).toHaveAttribute('inert', '');
  await page.keyboard.press('Escape');
  await expect(page.getByTestId('child-modal')).toBeHidden();
  await expect(page.getByTestId('child-trigger')).toBeFocused();
  await expect(page.getByTestId('parent')).not.toHaveAttribute('inert');
  await expect(page.getByTestId('parent')).toBeVisible();
});

test('later lower visual layer cannot take keyboard ownership', async ({ page }) => {
  await page.getByTestId('lower-trigger').click();
  await expect(page.getByTestId('parent')).toHaveCSS('z-index', '50');
  await expect(page.getByTestId('lower')).toHaveCSS('z-index', '40');
  await expect(page.getByTestId('lower')).toHaveAttribute('inert', '');
  await expect(page.getByTestId('lower-trigger')).toBeFocused();
});

test('native buttons, editor and form input dispatch exact actions', async ({ page }) => {
  await page.getByTestId('secondary').focus();
  await page.keyboard.press('Enter');
  await expect(page.getByTestId('counts')).toHaveText('0,0,1');
  await page.getByTestId('textarea').focus();
  await page.keyboard.press('Enter');
  await page.getByTestId('editor').focus();
  await page.keyboard.press('Enter');
  await expect(page.getByTestId('counts')).toHaveText('0,0,1');
  await page.getByTestId('form-input').focus();
  await page.keyboard.press('Enter');
  await expect(page.getByTestId('counts')).toHaveText('1,0,1');
  await page.getByTestId('cancel').focus();
  await page.keyboard.press('Enter');
  await expect(page.getByTestId('counts')).toHaveText('1,1,1');
  await expect(page.getByTestId('open')).toBeFocused();
});

test('conditional unmount with a removed trigger uses an eligible page fallback', async ({
  page,
}) => {
  await page.getByTestId('remove-trigger').click();
  await page.getByTestId('unmount').click();
  await expect(page.getByTestId('background-next')).toBeFocused();
  await expect(page.getByTestId('background')).not.toHaveAttribute('inert');
});

test('closing the whole parent/child tree releases isolation without stale restoration', async ({
  page,
}) => {
  await page.getByTestId('child-trigger').click();
  await page.getByTestId('child-confirm').click();
  await expect(page.getByTestId('parent')).toBeHidden();
  await expect(page.getByTestId('child-modal')).toBeHidden();
  await expect(page.getByTestId('open')).toBeFocused();
  await expect
    .poll(() => page.getByTestId('background').evaluate((el) => el.closest('[inert]') !== null))
    .toBe(false);
});

test('replacement dialog owns focus rather than the closing dialog trigger', async ({ page }) => {
  await page.getByTestId('handoff').click();
  await expect(page.getByTestId('primitive')).toBeFocused();
  await page.keyboard.press('Tab');
  await expect(page.getByTestId('primitive-first')).toBeFocused();
  await page.keyboard.press('Shift+Tab');
  await expect(page.getByTestId('primitive-last')).toBeFocused();
});

for (const popup of [false, true]) {
  test(`delayed autofocus does not steal from an early ${popup ? 'owned picker' : 'child'}`, async ({
    page,
  }) => {
    await page.keyboard.press('Escape');
    const time = new Date('2026-11-16T00:00:00Z');
    await page.clock.install({ time });
    await page.clock.pauseAt(time);
    await page.getByTestId(popup ? 'race-picker' : 'race-child').click();
    const target = page.getByTestId(popup ? 'race-select-listbox' : 'child-confirm');
    if (!popup) await target.focus();
    await expect(target).toBeFocused();
    await page.clock.runFor(100);
    await expect(target).toBeFocused();
    await page.clock.resume();
  });
}

test('container-only focus does not scroll a tall modal', async ({ page }) => {
  await page.keyboard.press('Escape');
  await page.getByTestId('container-toggle').click();
  const time = new Date('2026-11-16T00:00:00Z');
  await page.clock.install({ time });
  await page.clock.pauseAt(time);
  await page.getByTestId('open').click();
  await expect(page.getByTestId('parent')).toBeVisible();
  const scroller = page.getByTestId('scroller');
  await scroller.evaluate((el) => {
    el.scrollTop = 300;
  });
  await page.clock.runFor(100);
  await expect(page.getByTestId('parent')).toBeFocused();
  await expect.poll(() => scroller.evaluate((el) => el.scrollTop)).toBe(300);
  await page.clock.resume();
  await page.keyboard.press('Escape');
  await expect(page.getByTestId('open')).toBeFocused();
});

test('disabled modal submission prevents native form fall-through', async ({ page }) => {
  await page.getByTestId('disable-submit').click();
  await page.getByTestId('form-input').focus();
  await page.keyboard.press('Enter');
  await page.keyboard.press('Control+Enter');
  await expect(page.getByTestId('counts')).toHaveText('0,0,0');
  await page.getByTestId('disable-submit').click();
  await page.getByTestId('form-input').focus();
  await page.keyboard.press('Enter');
  await expect(page.getByTestId('counts')).toHaveText('1,0,0');
});

for (const [index, layer] of ['50', '60', '60', '70', '600'].entries()) {
  test(`stack class ${index} retains computed layer ${layer}`, async ({ page }) => {
    await page.keyboard.press('Escape');
    await page.getByTestId(`stack-${index}`).click();
    await page.getByTestId('open').click();
    await expect(page.getByTestId('parent')).toHaveCSS('z-index', layer);
  });
}

test('invisible backdrop preserves setup layout overrides and modal focus', async ({ page }) => {
  await page.keyboard.press('Escape');
  await page.getByTestId('no-backdrop-toggle').click();
  await page.getByTestId('open').click();
  const dialog = page.getByTestId('parent');
  await expect(dialog).toHaveCSS('background-color', 'rgba(0, 0, 0, 0)');
  await expect(dialog).toHaveCSS('backdrop-filter', 'none');
  await expect(dialog).toHaveCSS('align-items', 'center');
  await expect(dialog).toHaveCSS('padding-top', '0px');
  await expect
    .poll(() =>
      dialog.evaluate(
        (el) =>
          el.matches('.setup-modal') &&
          el.firstElementChild?.contains(document.querySelector('[data-testid="first"]'))
      )
    )
    .toBe(true);
  await page.keyboard.press('Escape');
  await expect(page.getByTestId('open')).toBeFocused();
});

test('inline flow has no overlay isolation or dialog semantics', async ({ page }) => {
  await page.keyboard.press('Escape');
  await page.getByTestId('inline-toggle').click();
  await page.getByTestId('open').click();
  await expect(page.getByTestId('first')).toBeVisible();
  await expect(page.getByTestId('parent')).toHaveCount(0);
  await expect
    .poll(() => page.getByTestId('background').evaluate((el) => el.closest('[inert]') !== null))
    .toBe(false);
  await page.getByTestId('background-next').focus();
  await expect(page.getByTestId('background-next')).toBeFocused();
});

for (const dark of [false, true]) {
  for (const branded of [false, true]) {
    test(`PortalModal keeps scoped semantic colors and keyboard ownership, dark=${dark}, branded=${branded}`, async ({
      page,
    }) => {
      await page.keyboard.press('Escape');
      if (dark) await page.getByTestId('portal-theme').click();
      if (branded) await page.getByTestId('portal-brand').click();
      await page.getByTestId('portal-open').click();
      const dialog = page.locator('#portal-flow');
      await expect(dialog).toHaveAccessibleName('Request help');
      const colors = await dialog.evaluate((el) => {
        const panel = el.querySelector('[data-testid="portal-dialog-panel"]');
        if (!panel) throw new Error('PortalModal panel is missing');
        const style = getComputedStyle(panel);
        const probe = document.createElement('span');
        probe.style.color = 'var(--ds-text)';
        probe.style.backgroundColor = 'var(--ds-surface-raised)';
        el.append(probe);
        const expected = getComputedStyle(probe);
        const result = {
          background: style.backgroundColor,
          text: style.color,
          expectedBackground: expected.backgroundColor,
          expectedText: expected.color,
        };
        probe.remove();
        return result;
      });
      expect(colors.background).toBe(colors.expectedBackground);
      expect(colors.text).toBe(colors.expectedText);
      await page.getByTestId('portal-last').focus();
      await page.keyboard.press('Tab');
      await expect(page.getByTestId('portal-dialog-close')).toBeFocused();
      await page.keyboard.press('Shift+Tab');
      await expect(page.getByTestId('portal-last')).toBeFocused();
      await page.getByTestId('portal-child-trigger').click();
      await expect(page.getByTestId('portal-child')).toHaveAccessibleName('Nested report');
      await page.keyboard.press('Escape');
      await expect(page.getByTestId('portal-child')).toBeHidden();
      await expect(page.getByTestId('portal-child-trigger')).toBeFocused();
      await page.keyboard.press('Escape');
      await expect(page.getByTestId('portal-open')).toBeFocused();
      await expect(page.getByTestId('portal-count')).toHaveText('1');
    });
  }
}

for (const titleless of [false, true]) {
  test(`PortalModal explicitly names a ${titleless ? 'title-less report' : 'custom header'}`, async ({
    page,
  }) => {
    await page.keyboard.press('Escape');
    await page.getByTestId(titleless ? 'portal-titleless' : 'portal-custom').click();
    await page.getByTestId('portal-open').click();
    await expect(page.locator('#portal-flow')).toHaveAccessibleName(
      titleless ? 'Report details' : 'Custom report'
    );
    await page.keyboard.press('Escape');
    await expect(page.getByTestId('portal-open')).toBeFocused();
  });
}
