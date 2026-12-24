import { describe, expect, test } from 'vitest';
import { fragments, widgetDefinition } from './fragments.js';

describe('plugin fragments', () => {
  const point = 'item.detail.actions';
  const section = { kind: 'section', pluginName: 'demo', id: 'delivery' };
  const show = { section: 'demo:delivery', target: { reveal: 'demo:results' } };
  const panel = {
    id: 'results',
    pluginName: 'demo',
    when: { workspaceIds: [12], itemTypeIds: [4], canEdit: true },
  };
  const registry = { [point]: [show, section], 'item.detail.sidebar': [panel] };

  test('reveal action and heading follow the target panel visibility', () => {
    const context = { workspaceId: '12', itemTypeId: 4, canEdit: true };
    expect(fragments(point, context, registry)).toEqual([section, show]);
    for (const other of [{ workspaceId: 14 }, { itemTypeId: 3 }, { canEdit: false }]) {
      expect(fragments(point, { ...context, ...other }, registry)).toEqual([]);
    }
    expect(fragments(point, {}, registry)).toEqual([]);
    expect(fragments(point, context, { [point]: [show, section] })).toEqual([]);
  });

  test('widget persistence records a qualified reference rather than executable assets', () => {
    expect(widgetDefinition('plugin:demo:summary')).toEqual({
      type: 'plugin-widget',
      config: { key: 'demo:summary' },
    });
  });

  test('bulk conditions must match every selected item, including mixed-workspace selections', () => {
    const entry = { when: { workspaceIds: [4, 7], itemTypeIds: [3], canEdit: true } };
    const resolve = (workspaceId, itemTypeId, canEdit = true) =>
      fragments('item.bulk.actions', {
        items: [{ workspaceId: 4, itemTypeId: 3 }, { workspaceId, itemTypeId }], canEdit,
      }, { 'item.bulk.actions': [entry] });
    expect(resolve(7, 3)).toEqual([entry]);
    expect(resolve(8, 3)).toEqual([]);
    expect(resolve(7, 1)).toEqual([]);
    expect(resolve(7, 3, false)).toEqual([]);
  });
});
