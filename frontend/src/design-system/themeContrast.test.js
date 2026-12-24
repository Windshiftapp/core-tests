import { readFileSync } from 'node:fs';
import { describe, expect, it } from 'vitest';
import { brandStyle } from '../lib/utils/brandStyle.js';

const parse = (source) =>
  Object.fromEntries(
    [...source.matchAll(/(--[\w-]+):\s*([^;]+);/g)].map((match) => [match[1], match[2].trim()])
  );
const luminance = (hex) =>
  hex
    .slice(1)
    .match(/../g)
    .map((c) => Number.parseInt(c, 16) / 255)
    .map((c) => (c <= 0.04045 ? c / 12.92 : ((c + 0.055) / 1.055) ** 2.4))
    .reduce((sum, c, i) => sum + c * [0.2126, 0.7152, 0.0722][i], 0);
const ratio = (foreground, background) => {
  const values = [luminance(foreground), luminance(background)].sort((a, b) => a - b);
  return (values[1] + 0.05) / (values[0] + 0.05);
};

for (const theme of ['light', 'dark']) {
  describe(`${theme} default semantic text contrast`, () => {
    const definitions = {
      ...parse(readFileSync('src/design-system/tokens/primitives.css', 'utf8')),
      ...parse(readFileSync(`src/design-system/tokens/themes/${theme}.css`, 'utf8')),
    };
    const resolve = (token) =>
      definitions[token].replace(/var\((--[\w-]+)\)/g, (_match, name) => resolve(name));
    for (const foreground of [
      '--ds-text',
      '--ds-text-subtle',
      '--ds-text-subtlest',
      '--ds-text-link',
    ]) {
      it(`${foreground} meets AA on page, raised, card and sunken surfaces`, () => {
        for (const background of [
          '--ds-surface',
          '--ds-surface-raised',
          '--ds-surface-card',
          '--ds-surface-sunken',
        ]) {
          expect(
            ratio(resolve(foreground), resolve(background)),
            `${foreground} on ${background}`
          ).toBeGreaterThanOrEqual(4.5);
        }
      });
    }
    it('pairs primary and danger fills with readable text in every interaction state', () => {
      for (const background of [
        '--ds-background-brand-bold',
        '--ds-background-brand-bold-hovered',
        '--ds-background-brand-bold-pressed',
      ]) {
        expect(
          ratio(resolve('--ds-text-on-interactive'), resolve(background))
        ).toBeGreaterThanOrEqual(4.5);
      }
      for (const background of [
        '--ds-background-danger-bold',
        '--ds-background-danger-bold-hovered',
      ]) {
        expect(ratio(resolve('--ds-text-on-danger'), resolve(background))).toBeGreaterThanOrEqual(
          4.5
        );
      }
    });
    it('pairs all selected result fills with readable text', () => {
      for (const status of ['success', 'danger', 'warning', 'neutral']) {
        expect(
          ratio(resolve('--ds-status-solid-text'), resolve(`--ds-status-${status}-solid`))
        ).toBeGreaterThanOrEqual(4.5);
      }
    });
  });
}

it('accepts shorthand branding and rejects invalid or transparent fills explicitly', () => {
  expect(brandStyle('#abc')).toContain('--ds-brand-color: #aabbcc');
  expect(brandStyle('#facc15')).toContain('--ds-text-on-interactive: #000000');
  expect(brandStyle('transparent')).toBeUndefined();
  expect(brandStyle('#ffffff00')).toBeUndefined();
  expect(brandStyle('red; display: none')).toBeUndefined();
});
