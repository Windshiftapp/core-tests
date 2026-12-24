import { expect, it } from 'vitest';
import { getTextColorForBackground } from './colorUtils.js';

it.each(['#ffffff', '#000000', '#16a34a', '#d97706', '#3b82f6', '#777777', '#123'])(
  'selects an opaque contrast-safe foreground for %s independent of theme',
  (color) => {
    const foreground = getTextColorForBackground(color);
    expect(['#000000', '#ffffff']).toContain(foreground);
    const expanded =
      color.length === 4 ? `#${[...color.slice(1)].map((c) => c + c).join('')}` : color;
    const luminance = (hex) =>
      hex
        .slice(1)
        .match(/../g)
        .map((c) => Number.parseInt(c, 16) / 255)
        .map((c) => (c <= 0.04045 ? c / 12.92 : ((c + 0.055) / 1.055) ** 2.4))
        .reduce((sum, c, i) => sum + c * [0.2126, 0.7152, 0.0722][i], 0);
    const values = [luminance(expanded), luminance(foreground)].sort((a, b) => a - b);
    expect((values[1] + 0.05) / (values[0] + 0.05)).toBeGreaterThanOrEqual(4.5);
  }
);
