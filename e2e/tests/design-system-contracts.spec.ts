import { expect, test } from '../fixtures/context-path';
import { modalPreview } from '../helpers/modal-preview';

let preview: Awaited<ReturnType<typeof modalPreview>>;
test.use({ storageState: { cookies: [], origins: [] } });
test.beforeAll(async () => {
  preview = await modalPreview('design-contracts');
});
test.afterAll(async () => {
  await preview?.close();
});
test.beforeEach(async ({ page }) => {
  await page.goto(preview.url);
  await expect(page.getByTestId('start')).toBeVisible();
});

for (const theme of ['light', 'dark']) {
  test(`link keyboard focus is visible in ${theme} and forced colors`, async ({ page }) => {
    await page.evaluate((theme) => (document.documentElement.dataset.colorMode = theme), theme);
    await page.getByTestId('start').focus();
    await page.keyboard.press('Tab');
    const link = page.getByTestId('link-action');
    await expect(link).toBeFocused();
    const indicator = () =>
      link.evaluate((el) => {
        const style = getComputedStyle(el);
        return (
          (style.outlineStyle !== 'none' && Number.parseFloat(style.outlineWidth) >= 2) ||
          (style.boxShadow !== 'none' && !style.boxShadow.includes('0px 0px 0px 0px'))
        );
      });
    await expect.poll(indicator).toBe(true);
    await page.emulateMedia({ forcedColors: 'active' });
    await expect(link).toHaveCSS('outline-style', 'solid');
  });

  test(`actual action/status/metadata contrast meets AA in ${theme}`, async ({ page }) => {
    await page.evaluate((theme) => (document.documentElement.dataset.colorMode = theme), theme);
    async function contrast(id: string) {
      return page.getByTestId(id).evaluate((el) => {
        const rgb = (value: string) => {
          const canvas = document.createElement('canvas');
          canvas.width = canvas.height = 1;
          const context = canvas.getContext('2d');
          if (!context) throw new Error('A canvas is required to resolve rendered colors');
          context.fillStyle = value;
          context.fillRect(0, 0, 1, 1);
          return [...context.getImageData(0, 0, 1, 1).data].slice(0, 3);
        };
        const luminance = (color: number[]) =>
          color
            .map((c) => c / 255)
            .map((c) => (c <= 0.04045 ? c / 12.92 : ((c + 0.055) / 1.055) ** 2.4))
            .reduce((sum, c, i) => sum + c * [0.2126, 0.7152, 0.0722][i], 0);
        const style = getComputedStyle(el);
        const fg = luminance(rgb(style.color));
        let node: Element | null = el;
        while (node && getComputedStyle(node).backgroundColor === 'rgba(0, 0, 0, 0)')
          node = node.parentElement;
        if (!node) throw new Error('The example must have an opaque rendered background');
        const bg = luminance(rgb(getComputedStyle(node).backgroundColor));
        return (Math.max(fg, bg) + 0.05) / (Math.min(fg, bg) + 0.05);
      });
    }
    const records: Record<string, number> = {};
    for (const id of [
      'primary',
      'danger',
      'selected',
      'branded',
      'result-passed',
      'result-failed',
      'result-blocked',
      'result-skipped',
      'metadata',
    ]) {
      records[id] = await contrast(id);
      expect(records[id], `${theme} ${id}`).toBeGreaterThanOrEqual(4.5);
      if (['primary', 'danger', 'selected', 'branded'].includes(id)) {
        const token =
          id === 'danger'
            ? '--ds-background-danger-bold-hovered'
            : '--ds-background-brand-bold-hovered';
        const target = await page.getByTestId(id).evaluate((el, token) => {
          const sample = document.createElement('span');
          sample.style.backgroundColor = getComputedStyle(el).getPropertyValue(token);
          el.append(sample);
          const color = getComputedStyle(sample).backgroundColor;
          sample.remove();
          return color;
        }, token);
        await page.getByTestId(id).hover();
        await expect(page.getByTestId(id)).toHaveCSS('background-color', target);
        records[`${id}-hover`] = await contrast(id);
        expect(records[`${id}-hover`], `${theme} ${id} hover`).toBeGreaterThanOrEqual(4.5);
      }
    }
    await test.info().attach(`${theme}-rendered-contrast`, {
      body: JSON.stringify(records, null, 2),
      contentType: 'application/json',
    });
  });
}

test('caller padding and link padding resolve in generated CSS', async ({ page }) => {
  await expect(page.getByTestId('compact')).toHaveCSS('padding-left', '8px');
  await expect(page.getByTestId('link-action')).toHaveCSS('padding-left', '0px');
  await expect(page.getByTestId('link-action')).toHaveCSS('padding-top', '0px');
  await expect(page.getByTestId('important-padding')).toHaveCSS('padding-left', '8px');
  await page.setViewportSize({ width: 900, height: 800 });
  await expect(page.getByTestId('scoped-padding')).toHaveCSS('padding-left', '16px');
  await page.getByTestId('scoped-padding').hover();
  await expect(page.getByTestId('scoped-padding')).toHaveCSS('padding-left', '24px');
  await page.getByTestId('start').hover();
  await page.setViewportSize({ width: 320, height: 800 });
  await expect(page.getByTestId('scoped-padding')).toHaveCSS('padding-left', '8px');
});

test('labels focus text, multiline and select controls; validation preserves descriptions', async ({
  page,
}) => {
  for (const id of ['name', 'description', 'state']) {
    await page.getByTestId(`${id}-label`).click();
    await expect(page.getByTestId(id)).toBeFocused();
  }
  const name = page.getByTestId('name');
  await expect(name).toHaveAccessibleName('Name');
  await expect(name).toHaveAccessibleDescription('Your display name');
  await page.getByTestId('validate').click();
  await expect(name).toBeFocused();
  await expect(name).toHaveAttribute('aria-invalid', 'true');
  await expect(name).toHaveAccessibleDescription('Name is required');
  await page.getByTestId('clear-error').click();
  await expect(name).not.toHaveAttribute('aria-invalid');
  await expect(name).toHaveAccessibleDescription('Your display name');
});

test('local tabs associate the active panel and scroll keyboard focus into view at text zoom', async ({
  page,
}) => {
  await page.setViewportSize({ width: 320, height: 800 });
  await page.evaluate(() => (document.documentElement.style.fontSize = '200%'));
  for (const prefix of ['tab', 'strip']) {
    const alpha = page.getByTestId(`${prefix}-alpha`);
    const beta = page.getByTestId(`${prefix}-beta`);
    await alpha.focus();
    await page.keyboard.press('End');
    await expect(beta).toBeFocused();
    await expect(beta).toHaveAttribute('tabindex', '0');
    await expect(beta).toHaveAttribute('aria-selected', 'true');
    await expect(alpha).toHaveAttribute('tabindex', '-1');
    expect(
      await beta.evaluate((el) => {
        const panel = document.getElementById(el.getAttribute('aria-controls') ?? '');
        return {
          role: panel?.getAttribute('role'),
          labelledBy: panel?.getAttribute('aria-labelledby'),
          tabId: el.id,
        };
      })
    ).toEqual({
      role: 'tabpanel',
      labelledBy: await beta.getAttribute('id'),
      tabId: await beta.getAttribute('id'),
    });
    const box = await beta.boundingBox();
    if (!box) throw new Error('The focused tab must have a rendered box');
    expect(box.x).toBeGreaterThanOrEqual(0);
    expect(box.x).toBeLessThan(320);
    await page.keyboard.press('Home');
    await expect(alpha).toBeFocused();
  }
});

test('pagination, repeated deletes and a modal close have stable keyboard names', async ({
  page,
}) => {
  const next = page.getByTestId('pagination-next');
  await expect(next).toHaveAccessibleName('Next page');
  await next.focus();
  await expect(page.getByTestId('tooltip')).toHaveText('Next page');
  await expect(next).toHaveAccessibleDescription('Next page');
  await page.keyboard.press('Escape');
  await expect(page.getByTestId('tooltip')).toBeHidden();
  await page.keyboard.press('Enter');
  await expect(page.getByTestId('page-number')).toHaveText('3');
  await expect(page.getByTestId('delete-alpha')).toHaveAccessibleName('Delete Alpha');
  await expect(page.getByTestId('delete-beta')).toHaveAccessibleName('Delete Beta');
  await page.getByTestId('open-modal').click();
  const close = page.getByTestId('modal-header-close');
  await expect(close).toHaveAccessibleName('Close');
  await close.focus();
  await page.keyboard.press('Enter');
  await expect(page.getByTestId('named-modal')).toBeHidden();
  await expect(page.getByTestId('open-modal')).toBeFocused();
});

test('the real status form labels its generated controls and its custom category picker', async ({
  page,
}) => {
  await page.getByTestId('open-status').click();
  await page.getByTestId('status-modal-name-label').click();
  await expect(page.getByTestId('status-modal-name')).toBeFocused();
  await expect(page.getByTestId('status-modal-name')).toHaveAccessibleName('Name');
  await expect(page.getByTestId('status-modal-category')).toHaveAccessibleName('Category');
  await expect(page.getByTestId('status-modal-category')).toHaveAttribute('aria-required', 'true');
  await page.getByTestId('status-modal-cancel').click();
  await expect(page.getByTestId('open-status')).toBeFocused();
});

test('Text defaults to the application body role', async ({ page }) => {
  const sizes = await page.getByTestId('body-text').evaluate((el) => {
    if (!el.firstElementChild) throw new Error('The body Text example must be rendered');
    return [getComputedStyle(el).fontSize, getComputedStyle(el.firstElementChild).fontSize];
  });
  expect(sizes[1]).toBe(sizes[0]);
});

test('Text roles retain their default weight while allowing explicit overrides', async ({
  page,
}) => {
  for (const [id, weight] of [
    ['heading-text', '600'],
    ['explicit-weight', '400'],
  ]) {
    const rendered = await page.getByTestId(id).evaluate((el) => {
      if (!el.firstElementChild) throw new Error('The Text example must be rendered');
      return getComputedStyle(el.firstElementChild).fontWeight;
    });
    expect(rendered).toBe(weight);
  }
});

test('form controls share a size and buttons stay compact', async ({ page }) => {
  for (const size of ['small', 'medium', 'large']) {
    const [button, input, select] = await Promise.all(
      ['button', 'input', 'select'].map(async (type) => {
        const box = await page.getByTestId(`${type}-${size}`).boundingBox();
        if (!box) throw new Error(`${type}-${size} must have a rendered box`);
        return box.height;
      })
    );
    // Inputs and selects share controlSizes.js, so equal sizes line up.
    expect(input, `${size}: input and select heights`).toBe(select);
    // Buttons are a deliberately compact control: they never exceed the
    // equivalent form control, and stay shorter once the control scale grows.
    expect(button, `${size}: button must not exceed the form control`).toBeLessThanOrEqual(input);
    if (size !== 'small') {
      expect(button, `${size}: button must stay compact`).toBeLessThan(input);
    }
  }
});

test('reduced motion suppresses spinner animation but retains loading feedback', async ({
  page,
}) => {
  const loading = page.getByTestId('loading');
  const animation = () =>
    loading.evaluate((el) => {
      const spinner = el.querySelector('[role="status"]');
      if (!spinner) throw new Error('Loading must retain its spinner status');
      const style = getComputedStyle(spinner);
      return { name: style.animationName, duration: style.animationDuration };
    });
  await page.emulateMedia({ reducedMotion: 'no-preference' });
  await expect.poll(async () => (await animation()).name).toBe('spin');
  await page.emulateMedia({ reducedMotion: 'reduce' });
  await expect.poll(async () => (await animation()).duration).toBe('1e-05s');
  await expect(loading).toHaveText('Loading…');
});

test('chip removal is contextual, at least 24px and restores adjacent focus', async ({ page }) => {
  const alpha = page.getByTestId('remove-Alpha');
  await expect(alpha).toHaveAccessibleName('Remove Alpha');
  const box = await alpha.boundingBox();
  if (!box) throw new Error('The chip removal control must have a rendered box');
  expect(box.width).toBeGreaterThanOrEqual(24);
  expect(box.height).toBeGreaterThanOrEqual(24);
  await alpha.focus();
  await page.keyboard.press('Enter');
  await expect(alpha).toBeHidden();
  await expect(page.getByTestId('remove-Beta')).toBeFocused();
  await page.keyboard.press('Space');
  await expect(page.getByTestId('remove-Beta')).toBeHidden();
  await expect(page.getByTestId('after-chips')).toBeFocused();
});
