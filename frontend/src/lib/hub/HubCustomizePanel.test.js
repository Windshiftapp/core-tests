import { render, screen } from '@testing-library/svelte';
import { expect, test, vi } from 'vitest';

vi.mock('../stores/hub.svelte.js', () => ({
  hubStore: {
    showCustomizePanel: true,
    activeSection: 'hero-gradient',
    saveCustomizations: vi.fn(),
  },
  gradients: [],
}));
vi.mock('../stores/i18n.svelte.js', () => ({ t: (key) => key }));

import HubCustomizePanel from './HubCustomizePanel.svelte';

test('the customization panel is named, interactive dialog content rather than isolated background', () => {
  render(HubCustomizePanel);
  const heading = screen.getByText('hub.customizeHub');
  const dialog = document.querySelector('[role="dialog"]');
  expect(dialog).toContainElement(heading);
  expect(dialog).toHaveAccessibleName('hub.customizeHub');
  const input = document.querySelector('input');
  input.focus();
  expect(input).toHaveFocus();
  expect(input.closest('[inert]')).toBeNull();
});
