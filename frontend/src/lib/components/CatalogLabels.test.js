import { cleanup, render, screen } from '@testing-library/svelte';
import { afterEach, beforeEach, describe, expect, it } from 'vitest';
import ItemPicker from '../pickers/ItemPicker.svelte';
import { i18n } from '../stores/i18n.svelte.js';
import ItemTypeIcon from './ItemTypeIcon.svelte';
import StatusBadge from './StatusBadge.svelte';

beforeEach(() => i18n.setLocale('en'));
afterEach(() => {
  cleanup();
  localStorage.clear();
  document.documentElement.lang = '';
  document.documentElement.dir = '';
});

describe('shared catalog labels', () => {
  it('uses status overrides ahead of names and labels', () => {
    render(StatusBadge, {
      status: { name: 'Open', label: 'Open', builtin_key: 'open', display_name: 'Bereit' },
    });

    expect(screen.getByText('Bereit')).toBeInTheDocument();
    expect(screen.queryByText('Open')).not.toBeInTheDocument();
  });

  it('uses an item-type override for the icon tooltip', () => {
    render(ItemTypeIcon, {
      itemType: { name: 'Request', display_name: 'Anfrage' },
      testId: 'localized-type-icon',
    });

    expect(screen.getByTestId('localized-type-icon')).toHaveAttribute('title', 'Anfrage');
  });

  it('uses localized labels in an unconfigured entity picker', () => {
    render(ItemPicker, {
      value: 8,
      items: [{ id: 8, name: 'Custom workflow', display_name: 'Eigener Ablauf' }],
    });

    expect(screen.getByText('Eigener Ablauf')).toBeInTheDocument();
    expect(screen.queryByText('Custom workflow')).not.toBeInTheDocument();
  });
});
