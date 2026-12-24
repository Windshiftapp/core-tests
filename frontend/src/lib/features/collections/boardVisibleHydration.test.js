import { describe, expect, test } from 'vitest';
import {
  loadedVisibleItemIDs,
  visibleCardUserIDs,
} from './boardHydration.js';

function itemsByID(items) {
  return new Map(items.map((item) => [item.id, item]));
}

const avatarField = {
  field_identifier: 'custom_field_5',
  field_type: 'custom',
  display_order: 0,
  display_mode: 'avatar',
};
const definitions = [{ id: 5, name: 'Reviewers', field_type: 'multi_user' }];

describe('board visible hydration', () => {
  test('keeps offscreen and collapsed cards out of optional reads', () => {
    const items = itemsByID([
      { id: 1, assignee_id: 11 },
      { id: 2, assignee_id: 22 },
      { id: 3, assignee_id: 33 },
    ]);

    // Only card 2 is intersecting; cards 1 and 3 are offscreen or collapsed.
    expect(loadedVisibleItemIDs(new Set([2]), items)).toEqual([2]);
    expect(visibleCardUserIDs(new Set([2]), items)).toEqual([22]);
  });

  test('ignores visible ids that are no longer loaded', () => {
    const items = itemsByID([{ id: 4, assignee_id: 44 }]);

    expect(loadedVisibleItemIDs(new Set([4, 99]), items)).toEqual([4]);
    expect(visibleCardUserIDs(new Set([4, 99]), items)).toEqual([44]);
  });

  test('deduplicates assignees shared by visible cards', () => {
    const items = itemsByID([
      { id: 5, assignee_id: 7 },
      { id: 6, assignee_id: 7 },
      { id: 7 },
    ]);

    expect(visibleCardUserIDs(new Set([5, 6, 7]), items)).toEqual([7]);
  });

  test('collects user ids from avatar-mode custom fields', () => {
    const items = itemsByID([
      {
        id: 8,
        assignee_id: 1,
        custom_field_values: { 5: [{ id: 2 }, { id: 3 }] },
      },
      { id: 9, custom_field_values: { 5: [4] } },
    ]);

    expect(
      visibleCardUserIDs(new Set([8, 9]), items, [avatarField], definitions),
    ).toEqual([1, 2, 3, 4]);
  });

  test('ignores text-mode fields and non-user custom fields', () => {
    const items = itemsByID([
      {
        id: 8,
        assignee_id: 1,
        custom_field_values: { 5: [2], 6: [3] },
      },
    ]);
    const fields = [
      avatarField,
      { ...avatarField, field_identifier: 'custom_field_6', display_mode: 'avatar' },
    ];
    const defs = [...definitions, { id: 6, name: 'Notes', field_type: 'text' }];

    expect(
      visibleCardUserIDs(new Set([8]), items, [avatarField], definitions),
    ).toEqual([1, 2]);
    expect(visibleCardUserIDs(new Set([8]), items, fields, defs)).toEqual([
      1, 2,
    ]);
    expect(
      visibleCardUserIDs(
        new Set([8]),
        items,
        [{ ...avatarField, display_mode: 'text' }],
        definitions,
      ),
    ).toEqual([1]);
  });
});
