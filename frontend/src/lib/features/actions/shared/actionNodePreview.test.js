import { beforeAll, describe, expect, it } from 'vitest';
import { i18n, t } from '../../../stores/i18n.svelte.js';
import { actionNodeDefinitions, nodePresentation, triggerLabel } from './actionNodeDefinitions.js';
import { buildNodePreview, PREVIEW_DETAIL_LIMIT } from './actionNodePreview.js';

beforeAll(() => i18n.setLocale('en'));
const preview = (type, config = {}, data = {}, triggerType) =>
  buildNodePreview({ type, config, triggerType }, data, t).rows;

describe('action preview baseline and regression contracts', () => {
  it('resolves renamed references and parent custom options by ID, even with duplicate labels', () => {
    const data = {
      priorities: { state: 'ready', items: [{ id: 3, name: 'Urgent' }] },
      customFields: { state: 'ready', items: [
        { customFieldId: 9, name: 'Region', type: 'select', completion: {
          values: [{ value: 42, label: 'West' }, { value: 43, label: 'East' }],
        } },
      ] },
    };
    const rows = preview('set_field', { field_name: 'priority_id', value: '3', value_display_name: 'Old' }, data);
    expect(rows.at(-1).value).toBe('Urgent');
    const config = { field_name: 'parent.custom_field_9', operator: 'eq', value: '42' };
    expect(preview('condition', config, data).at(-1).value).toBe('West');
    data.customFields.items[0].completion.values = [{ value: 43, label: 'West' }];
    expect(preview('condition', config, data).at(-1).value).toContain('name unavailable');
    expect(preview('set_field', { field_name: 'parent_id', value: '8', value_display_name: 'Private' },
      { parents: { state: 'error', items: [] } }).at(-1).value).not.toContain('Private');
  });
  it.each([
    [
      'transition_item',
      { target: { mode: 'explicit', status_id: '7' } },
      [
        { key: 'target', label: 'Target', value: 'Status #7 (name unavailable)' },
        { key: 'skipMatching', label: 'Skip matching', value: 'Yes' },
      ],
    ],
    [
      'set_field',
      { target: 'custom_field', custom_field_id: 8, field_name: '', value: false },
      [
        { key: 'field', label: 'Field', value: 'Custom field #8 (name unavailable)' },
        { key: 'value', label: 'Value', value: 'false' },
      ],
    ],
    [
      'set_field',
      { field_name: 'title', value: 0 },
      [
        { key: 'field', label: 'Field', value: 'Title' },
        { key: 'value', label: 'Value', value: '0' },
      ],
    ],
    [
      'set_field',
      { field_name: 'title', value: '' },
      [
        { key: 'field', label: 'Field', value: 'Title' },
        { key: 'value', label: 'Value', value: 'Clear value' },
      ],
    ],
    [
      'execute_script',
      { source: 'return "hidden";\n// hidden' },
      [
        { key: 'source', label: 'Source', value: '2 lines configured' },
        { key: 'output', label: 'Output', value: 'script_result' },
        { key: 'timeout', label: 'Timeout', value: '5000 ms' },
        { key: 'maxAPICalls', label: 'Maximum API calls', value: '50' },
      ],
    ],
    [
      'related_items',
      { relation: 'ancestors' },
      [
        { key: 'relation', label: 'Relation', value: 'Ancestors' },
        { key: 'scope', label: 'Scope', value: 'Same workspace' },
        { key: 'maxItems', label: 'Maximum items', value: '1000' },
      ],
    ],
    [
      'notify_user',
      { recipients: ['assignee', 'creator', '7'], message: 'Hello', recipient_type: 'creator' },
      [
        {
          key: 'recipients',
          label: 'Recipients',
          value: 'Assignee, Creator, User #7 (name unavailable)',
        },
        { key: 'message', label: 'Message', value: 'Hello' },
        { key: 'includeLink', label: 'Include link (configured)', value: 'No' },
        {
          key: 'linkBehavior',
          label: 'Link behavior',
          value: 'Workspace notifications link to the item regardless of this flag',
        },
      ],
    ],
    [
      'notify_user',
      { user_id: 7 },
      [
        { key: 'recipients', label: 'Recipients', value: 'User #7 (name unavailable)' },
        { key: 'message', label: 'Message', value: 'Not configured' },
        { key: 'includeLink', label: 'Include link (configured)', value: 'No' },
        {
          key: 'linkBehavior',
          label: 'Link behavior',
          value: 'Workspace notifications link to the item regardless of this flag',
        },
      ],
    ],
  ])('%s formats meaningful persisted values exactly', (type, config, rows) => {
    const original = structuredClone(config);
    expect(preview(type, config)).toEqual(rows);
    expect(config).toEqual(original);
  });

  it('C05 distinguishes unrestricted, completed false, and combined constraints', () => {
    expect(preview('trigger', {}, {}, 'status_transition')).toEqual([
      { key: 'trigger', label: 'Trigger', value: 'Status Transition' },
      { key: 'from', label: 'From', value: 'Any status' },
      { key: 'to', label: 'To', value: 'Any status' },
      { key: 'cascades', label: 'Respond to cascades', value: 'No' },
    ]);
    expect(
      preview('trigger', { to_status_category_completed: true }, {}, 'status_transition')[2]
    ).toEqual({ key: 'to', label: 'To', value: 'Any completed status' });
    expect(
      preview(
        'trigger',
        { to_status_id: 7, to_status_category_completed: false },
        { statuses: { items: [{ id: 7, name: 'Open' }], state: 'ready' } },
        'status_transition'
      )[2]
    ).toEqual({ key: 'to', label: 'To', value: 'Open; Any non-completed status' });
  });

  it('C08 ignores stale status constraints for another active trigger', () => {
    expect(preview('trigger', { from_status_id: 7 }, {}, 'item_created')).toEqual([
      { key: 'trigger', label: 'Trigger', value: 'Item Created' },
      { key: 'itemType', label: 'Item type', value: 'Any item type' },
      { key: 'cascades', label: 'Respond to cascades', value: 'No' },
    ]);
  });

  it('prefers current names to hints and distinguishes loading from unavailable', () => {
    expect(
      preview(
        'round_robin_assign',
        { team_id: 7, team_name: 'Old' },
        { teams: { items: [{ id: '7', name: 'Current' }], state: 'ready' } }
      )
    ).toEqual([
      { key: 'team', label: 'Team', value: 'Current' },
      { key: 'skipOnLeave', label: 'Skip members on leave', value: 'No' },
      { key: 'useSubstitutes', label: 'Use leave substitutes', value: 'No' },
    ]);
    expect(
      preview('set_status', { status_id: 7 }, { statuses: { items: [], state: 'loading' } })
    ).toEqual([{ key: 'target', label: 'Target', value: 'Status #7 (loading name)' }]);
    expect(
      preview('set_status', { status_id: 7 }, { statuses: { items: [], state: 'error' } })
    ).toEqual([{ key: 'target', label: 'Target', value: 'Status #7 (name unavailable)' }]);
  });

  it.each(Object.keys(actionNodeDefinitions))(
    '%s handles missing and malformed config without mutation',
    (type) => {
      for (const config of [null, false, 0, 'malformed', [], { unexpected: true }]) {
        const result = preview(type, config, {}, 'manual');
        expect(result.length).toBeGreaterThan(0);
        expect(new Set(result.map((row) => row.key)).size).toBe(result.length);
        for (const row of result) {
          expect(typeof row.label).toBe('string');
          expect(typeof row.value).toBe('string');
          expect(row.detail?.length || 0).toBeLessThanOrEqual(PREVIEW_DETAIL_LIMIT);
        }
      }
    }
  );

  it.each(['future_node', '__proto__', 'constructor'])(
    'does not invent executable semantics for unknown type %s',
    (type) => {
      expect(preview(type, { secret: 'not displayed' })).toEqual([
        { key: 'unsupported', label: 'Unsupported', value: `Unsupported node type: ${type}` },
      ]);
      expect(nodePresentation(type, t).layout).toBeNull();
      expect(nodePresentation('future_node', t, 'Future')).toMatchObject({ label: 'Future' });
    }
  );

  it('uses catalog fallbacks and resolves translations on every call', () => {
    expect(nodePresentation('set_field', (key) => key, 'Catalog field').label).toBe(
      'Catalog field'
    );
    expect(nodePresentation('set_field', () => 'Translated').label).toBe('Translated');
    expect(triggerLabel('scm_pr_merged', t)).toBe('SCM pull request merged');
  });

  it('bounds safe content and collections without dropping rows', () => {
    const rows = preview('notify_user', {
      recipients: ['assignee', 'creator', '1', '2'],
      message: `<script>${'x'.repeat(1500)}`,
    });
    expect(rows[0].value).toBe('Assignee, Creator, User #1 (name unavailable); +1 more');
    expect(rows[0].detail).toBe(
      'Assignee, Creator, User #1 (name unavailable), User #2 (name unavailable)'
    );
    expect(rows[1].value.length).toBe(120);
    expect(rows[1].detail).toMatch(/\[truncated\]$/);
    expect(rows[1].detail.length).toBeLessThanOrEqual(1000);
  });

  it.each([
    [
      'https://alice:password@example.com/path?token=secret&n=5#private',
      'https://example.com/path?token=%E2%80%A6&n=%E2%80%A6',
    ],
    ['{{host}}/private?secret=value', 'URL configured (template or unavailable safe URL)'],
    ['malformed/private-secret', 'URL configured (template or unavailable safe URL)'],
  ])('redacts URL %s before creating compact or detail text', (url_template, safe) => {
    expect(
      preview('http_request', {
        url_template,
        body: 'raw-body-secret',
        headers: { Authorization: 'header-secret' },
      })
    ).toEqual([
      { key: 'method', label: 'Method', value: 'GET' },
      { key: 'url', label: 'URL', value: safe },
      { key: 'capability', label: 'Capability', value: 'None' },
      { key: 'output', label: 'Output', value: 'Not selected' },
      { key: 'body', label: 'Body', value: 'Configured (text); contents hidden' },
      { key: 'headers', label: 'Headers (1)', value: 'Authorization' },
    ]);
  });
});
