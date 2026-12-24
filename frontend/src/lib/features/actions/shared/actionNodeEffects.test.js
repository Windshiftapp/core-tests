import { beforeAll, describe, expect, it } from 'vitest';
import { i18n, t } from '../../../stores/i18n.svelte.js';
import { conditionOperators, workspaceConditionOperators } from '../conditionOperators.js';
import { buildNodePreview } from './actionNodePreview.js';

beforeAll(() => i18n.setLocale('en'));
const ready = (items) => ({ items, state: 'ready' });
const data = {
  domain: 'workspace',
  statuses: ready([{ id: 7, name: 'Done' }]),
  itemTypes: ready([{ id: 2, name: 'Bug' }]),
  linkTypes: ready([{ id: 3, name: 'Blocks' }]),
  users: ready([{ id: 4, first_name: 'Ada', last_name: 'Lovelace' }]),
  customFields: ready([{ customFieldId: 8, id: 'cf_8', name: 'Risk' }]),
  milestones: ready([{ id: 5, name: 'Release' }]),
  labels: ready([{ id: 6, name: 'Urgent' }]),
  roles: ready([{ id: 9, name: 'Reviewer' }]),
  allowedRoleIds: [9],
};
function rows(type, config, editorData = data, triggerType) {
  return buildNodePreview({ type, config, triggerType }, editorData, t).rows.map(
    ({ key, value }) => [key, value]
  );
}

describe('trigger and effect inventory (C1)', () => {
  it.each([
    [{}, 'Any author'],
    [{ from_customer: true }, 'Customer'],
    [{ from_customer: false }, 'Agent'],
  ])('preserves the three comment-author states for %j', (config, author) => {
    expect(rows('trigger', config, data, 'comment_created')).toEqual([
      ['trigger', 'Comment created'],
      ['author', author],
      ['cascades', 'No'],
    ]);
  });

  it('identifies an inactive private response without exposing its body', () => {
    expect(
      rows(
        'insert_canned_response',
        { canned_response_id: 12 },
        {
          ...data,
          cannedResponses: ready([
            {
              id: 12,
              name: 'Internal note',
              is_private: true,
              is_active: false,
              body: 'Never render this body',
            },
          ]),
        }
      )
    ).toEqual([
      ['response', 'Internal note'],
      ['visibility', 'Private'],
      ['availability', 'Inactive response; execution unavailable'],
    ]);
  });
  it.each([
    [
      'status_transition',
      { from_status_id: 7, to_status_category_completed: false },
      [
        ['trigger', 'Status Transition'],
        ['from', 'Done'],
        ['to', 'Any non-completed status'],
        ['cascades', 'No'],
      ],
    ],
    [
      'status_loop',
      { item_type_id: 2 },
      [
        ['trigger', 'Status Loop'],
        ['to', 'Any status'],
        ['itemType', 'Bug'],
        ['cascades', 'No'],
      ],
    ],
    [
      'item_created',
      {},
      [
        ['trigger', 'Item Created'],
        ['itemType', 'Any item type'],
        ['cascades', 'No'],
      ],
    ],
    [
      'item_updated',
      { field_name: 'custom_field_8', item_type_id: 2, respond_to_cascades: true },
      [
        ['trigger', 'Item Updated'],
        ['field', 'Risk'],
        ['itemType', 'Bug'],
        ['cascades', 'Yes'],
      ],
    ],
    [
      'item_linked',
      { link_type_id: 3 },
      [
        ['trigger', 'Item Linked'],
        ['linkType', 'Blocks'],
        ['cascades', 'No'],
      ],
    ],
    [
      'comment_created',
      { from_customer: false },
      [
        ['trigger', 'Comment created'],
        ['author', 'Agent'],
        ['cascades', 'No'],
      ],
    ],
    [
      'item_inactive',
      { inactive_hours: 24, item_type_id: 2 },
      [
        ['trigger', 'Item inactive'],
        ['itemType', 'Bug'],
        ['inactiveHours', '24 hours'],
        ['cascades', 'No'],
      ],
    ],
    [
      'sla_breached',
      { metric: 'ignored' },
      [
        ['trigger', 'SLA breached'],
        ['cascades', 'No'],
      ],
    ],
    [
      'sla_warning',
      { threshold: 10 },
      [
        ['trigger', 'SLA warning'],
        ['cascades', 'No'],
      ],
    ],
    [
      'manual',
      { respond_to_cascades: true },
      [
        ['trigger', 'Manual'],
        ['invocation', 'Human-invoked'],
        ['access', 'Reviewer'],
      ],
    ],
    ...[
      ['scm_tag_created', 'SCM tag created'],
      ['scm_release_branch_created', 'SCM release branch created'],
      ['scm_pr_linked', 'SCM pull request linked'],
      ['scm_pr_merged', 'SCM pull request merged'],
    ].map(([type, label]) => [
      type,
      { workspace_repository_id: 10, repository_full_name: 'org/repo', respond_to_cascades: true },
      [
        ['trigger', label],
        ['repository', 'Repository #10 (name unavailable)'],
        ['repositoryName', 'org/repo'],
      ],
    ]),
  ])('%s shows only runtime-applicable trigger constraints', (triggerType, config, expected) => {
    expect(rows('trigger', config, data, triggerType)).toEqual(expected);
  });

  it.each([
    [
      'asset_created',
      [
        ['trigger', 'Asset created'],
        ['assetType', 'Server'],
        ['cascades', 'No'],
      ],
    ],
    [
      'asset_updated',
      [
        ['trigger', 'Asset updated'],
        ['assetType', 'Server'],
        ['cascades', 'No'],
      ],
    ],
    [
      'asset_status_changed',
      [
        ['trigger', 'Asset status changed'],
        ['from', 'Any status'],
        ['to', 'In service'],
        ['assetType', 'Server'],
        ['cascades', 'No'],
      ],
    ],
    [
      'manual',
      [
        ['trigger', 'Manual'],
        ['fieldScope', 'Server'],
        ['invocation', 'Human-invoked'],
      ],
    ],
  ])('%s uses asset-only taxonomy; manual type is field scope', (triggerType, expected) => {
    expect(
      rows(
        'trigger',
        { asset_type_id: 2, to_status_id: 7, to_status_category_completed: true },
        {
          ...data,
          domain: 'asset',
          assetTypes: ready([{ id: 2, name: 'Server' }]),
          statuses: ready([{ id: 7, name: 'In service' }]),
        },
        triggerType
      )
    ).toEqual(expected);
  });

  it.each([
    [
      'set_field',
      { target: 'custom_field', custom_field_id: 8, field_display_name: 'Old', value: false },
      [
        ['field', 'Risk'],
        ['value', 'false'],
      ],
    ],
    [
      'set_field',
      { field_name: 'assignee_id', value: '' },
      [
        ['field', 'Assignee'],
        ['value', 'Unassigned'],
      ],
    ],
    [
      'set_field',
      { field_name: 'assignee_id', value: '4', value_display_name: 'Old' },
      [
        ['field', 'Assignee'],
        ['value', 'Ada Lovelace'],
      ],
    ],
    [
      'set_field',
      { field_name: 'milestone_ids', value: '[]' },
      [
        ['field', 'Milestone'],
        ['value', 'Clear milestones'],
      ],
    ],
    [
      'set_field',
      { field_name: 'milestone_id', value: '[5]' },
      [
        ['field', 'Milestone'],
        ['value', 'Release'],
      ],
    ],
    [
      'transition_item',
      {
        target: { mode: 'category_name', category_name: 'Closed' },
        skip_if_already_matching: false,
      },
      [
        ['target', 'Category: Closed'],
        ['fallback', 'First terminal status in this item’s workflow'],
        ['skipMatching', 'No'],
      ],
    ],
    [
      'transition_item',
      { target: { status_id: 7 } },
      [
        ['target', 'Done'],
        ['skipMatching', 'Yes'],
      ],
    ],
    [
      'add_comment',
      { content: 'Hello', is_private: false },
      [
        ['content', 'Hello'],
        ['visibility', 'Public; private trigger comments remain private'],
      ],
    ],
    [
      'add_comment',
      { content: '', is_private: true },
      [
        ['content', 'Not configured'],
        ['visibility', 'Private'],
      ],
    ],
    [
      'notify_user',
      { recipients: ['assignee', '4'], title: 'Alert', message: 'Update', include_link: false },
      [
        ['recipients', 'Assignee, Ada Lovelace'],
        ['message', 'Update'],
        ['title', 'Alert'],
        ['includeLink', 'No'],
        ['linkBehavior', 'Workspace notifications link to the item regardless of this flag'],
      ],
    ],
    [
      'notify_customer',
      { subject: 'Hello' },
      [
        ['message', 'Not configured'],
        ['subject', 'Hello'],
        ['destination', 'Email to the item’s portal customer'],
        ['visibility', 'Skipped for private trigger comments'],
      ],
    ],
    [
      'insert_canned_response',
      { canned_response_id: 12 },
      [
        ['response', 'Response #12 (name unavailable)'],
        ['visibility', 'name unavailable'],
      ],
    ],
    [
      'adjust_labels',
      { add_label_ids: [6], remove_label_ids: [11] },
      [
        ['addLabels', 'Urgent'],
        ['removeLabels', 'Label #11 (name unavailable)'],
      ],
    ],
    [
      'condition',
      { field_name: 'parent.custom_field_8', operator: 'is_empty', value: 'stale' },
      [
        ['field', 'Risk'],
        ['scope', 'Parent item'],
        ['operator', 'Is Empty'],
      ],
    ],
    [
      'condition',
      { field_name: 'open_child_count', operator: 'gt', value: 0 },
      [
        ['field', 'Open child count'],
        ['scope', 'This item'],
        ['operator', 'Greater Than'],
        ['value', '0'],
      ],
    ],
    [
      'related_items',
      {
        relation: 'linked',
        link_type_id: 3,
        link_direction: 'incoming',
        max_items: 0,
        cross_workspace: false,
      },
      [
        ['relation', 'Linked items'],
        ['linkType', 'Blocks'],
        ['direction', 'Incoming'],
        ['scope', 'Same workspace'],
        ['maxItems', '1000'],
      ],
    ],
    [
      'round_robin_assign',
      { team_id: 10, skip_on_leave_members: false, use_leave_substitutes: true },
      [
        ['team', 'Team #10 (name unavailable)'],
        ['skipOnLeave', 'No'],
        ['useSubstitutes', 'Yes'],
      ],
    ],
  ])('%s displays targets, clear/default values and behavior flags', (type, config, expected) => {
    const copy = structuredClone(config);
    expect(rows(type, config)).toEqual(expected);
    expect(config).toEqual(copy);
  });

  it('does not broaden either domain’s condition picker', () => {
    expect(conditionOperators.map((entry) => entry.value)).toEqual([
      'eq',
      'ne',
      'contains',
      'not_contains',
      'starts_with',
      'ends_with',
    ]);
    expect(workspaceConditionOperators(t).map((entry) => entry.value)).toEqual([
      'eq',
      'ne',
      'contains',
      'gt',
      'lt',
      'is_empty',
      'is_not_empty',
    ]);
  });

  it('updates manual roles from current unsaved values and never uses another domain’s type names', () => {
    expect(rows('trigger', {}, { ...data, allowedRoleIds: [] }, 'manual')).toEqual([
      ['trigger', 'Manual'],
      ['invocation', 'Human-invoked'],
      ['access', 'All workspace editors'],
    ]);
    expect(
      rows(
        'trigger',
        { asset_type_id: 2 },
        { ...data, domain: 'asset', assetTypes: { items: [], state: 'error' } },
        'asset_created'
      )
    ).toEqual([
      ['trigger', 'Asset created'],
      ['assetType', 'Asset type #2 (name unavailable)'],
      ['cascades', 'No'],
    ]);
  });
});
