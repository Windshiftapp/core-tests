import { render } from '@testing-library/svelte';
import { expect, test } from 'vitest';

import Card from './Card.svelte';

test('a linked card lays out as a block so its surface wraps the body', () => {
  const { getByTestId } = render(Card, {
    props: { href: '/workspaces/1/pages/2', dataTestid: 'linked-card' },
  });

  const card = getByTestId('linked-card');
  expect(card.tagName).toBe('A');
  expect(card.className).toContain('block');
});

test('a linked card keeps a display utility supplied by the caller', () => {
  const { getByTestId } = render(Card, {
    props: {
      href: '/workspaces/1/pages/2',
      class: 'flex flex-col',
      dataTestid: 'caller-flex-card',
    },
  });

  const card = getByTestId('caller-flex-card');
  expect(card.className).toContain('flex');
  expect(card.className).not.toContain('block');
});
