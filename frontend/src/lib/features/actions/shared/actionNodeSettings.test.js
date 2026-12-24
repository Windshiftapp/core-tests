import { beforeAll, describe, expect, it } from 'vitest';
import { i18n, t } from '../../../stores/i18n.svelte.js';
import { buildNodePreview } from './actionNodePreview.js';

beforeAll(() => i18n.setLocale('en'));
const ready = (items) => ({ items, state: 'ready' });
const data = {
  domain: 'workspace',
  assetSets: ready([
    { id: 1, name: 'Inventory' },
    { id: 2, name: 'Other set' },
  ]),
  assetReferenceFields: ready([{ id: 9, field_name: 'linked_asset', name: 'Assigned device' }]),
  customFields: ready([{ customFieldId: 10, id: 'cf_10', name: 'Risk' }]),
  assetDestinations: {
    1: {
      types: ready([{ id: 7, name: 'Server' }]),
      categories: ready([{ id: 3, name: 'Production' }]),
      statuses: ready([{ id: 4, name: 'In stock', is_default: true }]),
    },
    2: {
      types: ready([{ id: 7, name: 'Wrong scope type' }]),
      statuses: ready([{ id: 4, name: 'Wrong scope status' }]),
    },
  },
  assetFieldsByType: {
    '1:7': ready([{ custom_field_id: 8, field_name: 'serial', name: 'Serial number' }]),
  },
  workspaceDestinations: {
    5: {
      workspace: ready([{ id: 5, name: 'Support' }]),
      types: ready([{ id: 7, name: 'Incident' }]),
    },
  },
  itemTypes: ready([{ id: 7, name: 'Do not use source workspace type' }]),
  capabilitiesByType: {
    docker_environment: ready([{ id: 11, name: 'Builder' }]),
    http_client: ready([{ id: 12, name: 'Read deployment' }]),
    llm_connection: ready([{ id: 13, name: 'Model connection' }]),
    runner_pool: ready([{ id: 14, name: 'Remote builders' }]),
  },
};
function rows(type, config, editorData = data) {
  return buildNodePreview({ type, config }, editorData, t).rows.map(({ key, value }) => [
    key,
    value,
  ]);
}

describe('destination and execution-setting inventory (C2)', () => {
  it('keeps all mapping sources and values in safe detail when compact entries are shortened', () => {
    const result = buildNodePreview(
      {
        type: 'update_asset',
        config: {
          asset_set_id: 1,
          asset_type_id: 7,
          field_mappings: [
            { target_field_id: '8', source_type: 'item_field', source_value: 'cf_10' },
            { target_field_id: 'serial', source_type: 'literal', source_value: false },
            { target_field_id: 'title', source_type: 'variable', source_value: '{{item.title}}' },
          ],
        },
      },
      data,
      t
    );
    expect(result.rows.find((row) => row.key === 'mappings').detail).toBe(
      'Serial number ← Item field: Risk, Serial number ← Literal: false, Title ← Template: {{item.title}}'
    );
  });

  it('shows omitted milestone attachment flags as true runtime defaults', () => {
    expect(rows('create_milestone', { upsert_key_template: 'release' })).toEqual([
      ['upsertKey', 'release'],
      ['name', 'Upsert key (default)'],
      ['description', 'None'],
      ['branchStatus', 'planning'],
      ['tagStatus', 'in-progress'],
      ['attachRelease', 'Yes'],
      ['attachCommitItems', 'Yes'],
      ['category', 'None'],
    ]);
  });
  it.each([
    [
      'update_asset',
      {
        source_field_id: 'linked_asset',
        asset_set_id: 1,
        asset_type_id: 7,
        field_mappings: [
          { target_field_id: '8', source_type: 'item_field', source_value: 'cf_10' },
          { target_field_id: 'serial', source_type: 'literal', source_value: false },
          { target_field_id: 'title', source_type: 'variable', source_value: '{{item.title}}' },
        ],
      },
      [
        ['field', 'Assigned device'],
        ['assetSet', 'Inventory'],
        ['assetType', 'Server'],
        [
          'mappings',
          'Serial number ← Item field:…, Serial number ← Literal: fa…, Title ← Template: {{item.ti…',
        ],
      ],
    ],
    [
      'create_asset',
      {
        asset_set_id: 1,
        asset_type_id: 7,
        title: 'Device {{item.title}}',
        description: 'From request',
        asset_tag: 'LAP-{{item.id}}',
        category_id: 3,
        status_id: 4,
      },
      [
        ['assetSet', 'Inventory'],
        ['assetType', 'Server'],
        ['title', 'Device {{item.title}}'],
        ['description', 'From request'],
        ['assetTag', 'LAP-{{item.id}}'],
        ['category', 'Production'],
        ['initialStatus', 'In stock'],
        ['mappings', 'None'],
      ],
    ],
    [
      'create_asset',
      { asset_set_id: 1, title: 'Partial' },
      [
        ['assetSet', 'Inventory'],
        ['assetType', 'Not selected'],
        ['title', 'Partial'],
        ['description', 'None'],
        ['assetTag', 'Generated automatically'],
        ['category', 'None'],
        ['initialStatus', 'Asset set default: In stock'],
        ['mappings', 'None'],
      ],
    ],
    [
      'create_item',
      { workspace_id: 5, item_type_id: 7, title: 'Ticket', description: 'From {{asset.title}}' },
      [
        ['workspace', 'Support'],
        ['itemType', 'Incident'],
        ['title', 'Ticket'],
        ['description', 'From {{asset.title}}'],
      ],
    ],
    [
      'create_milestone',
      {
        upsert_key_template: '{{ref.short}}',
        attach_release_on_tag: false,
        attach_commit_issues: false,
        category_id: 2,
      },
      [
        ['upsertKey', '{{ref.short}}'],
        ['name', 'Upsert key (default)'],
        ['description', 'None'],
        ['branchStatus', 'planning'],
        ['tagStatus', 'in-progress'],
        ['attachRelease', 'No'],
        ['attachCommitItems', 'No'],
        ['category', 'Category #2 (name unavailable)'],
      ],
    ],
    [
      'container_run',
      { capability_id: 11, output_field: 'container', timeout_secs: 0, pool_capability_id: 14 },
      [
        ['capability', 'Builder'],
        ['output', 'container'],
        ['timeout', '300 seconds (local only; remote lifetime is runner-controlled)'],
        ['routing', 'Remote builders'],
      ],
    ],
    [
      'container_run',
      { capability_id: 11 },
      [
        ['capability', 'Builder'],
        ['output', 'Not selected'],
        ['timeout', '300 seconds'],
        ['routing', 'Local runner'],
      ],
    ],
    [
      'http_request',
      {
        method: 'POST',
        url_template: 'https://user:pass@example.test/path?token=private#secret',
        capability_id: 12,
        output_field: 'response',
        body: '{"password":"hidden-body"}',
        headers: { Authorization: 'hidden-header', 'X-Request-ID': 'hidden-id' },
      },
      [
        ['method', 'POST'],
        ['url', 'https://example.test/path?token=%E2%80%A6'],
        ['capability', 'Read deployment'],
        ['output', 'response'],
        ['body', 'Configured (object); contents hidden'],
        ['headers', 'Authorization, X-Request-ID'],
      ],
    ],
    [
      'ai_extract',
      {
        capability_id: 13,
        prompt: 'Extract a ticket',
        output_schema:
          '{"type":"object","properties":{"summary":{"type":"string"},"risk":{"type":"number"}}}',
        output_field: 'extracted',
      },
      [
        ['model', 'Model connection'],
        ['input', 'Not selected'],
        ['output', 'extracted'],
        ['prompt', 'Extract a ticket'],
        ['schema', 'summary: string, risk: number'],
      ],
    ],
    [
      'ai_agent',
      {
        capability_id: 13,
        prompt: 'Review {{item.title}}',
        input_fields: ['item.title', 'extracted'],
        tools: ['12'],
        max_steps: 0,
        output_field: 'answer',
      },
      [
        ['model', 'Model connection'],
        ['prompt', 'Review {{item.title}}'],
        ['input', 'item.title, extracted'],
        ['tools', 'Read deployment'],
        ['maxSteps', '10'],
        ['output', 'answer'],
      ],
    ],
    [
      'execute_script',
      {
        source: '\nreturn "never-display";\n',
        output_variable: ' result ',
        timeout_ms: 0,
        max_api_calls: 0,
      },
      [
        ['source', '1 line configured'],
        ['output', 'result'],
        ['timeout', '5000 ms'],
        ['maxAPICalls', '50'],
      ],
    ],
    [
      'execute_script',
      { source: 'return 1;', timeout_ms: 30001, max_api_calls: 51 },
      [
        ['source', '1 line configured'],
        ['output', 'script_result'],
        ['timeout', '5000 ms'],
        ['maxAPICalls', '50'],
      ],
    ],
    [
      'execute_script',
      { source: '', timeout_ms: 100, max_api_calls: 1 },
      [
        ['source', 'Not configured'],
        ['output', 'script_result'],
        ['timeout', '100 ms'],
        ['maxAPICalls', '1'],
      ],
    ],
  ])('%s exposes settings exactly without normalization or execution', (type, config, expected) => {
    const original = structuredClone(config);
    expect(rows(type, config)).toEqual(expected);
    expect(config).toEqual(original);
  });

  it('does not resolve colliding taxonomy IDs from another destination', () => {
    const denied = {
      ...data,
      assetDestinations: {
        ...data.assetDestinations,
        1: { types: { items: [], state: 'error' }, statuses: { items: [], state: 'error' } },
      },
    };
    expect(
      rows('create_asset', { asset_set_id: 1, asset_type_id: 7, status_id: 4 }, denied)
    ).toEqual([
      ['assetSet', 'Inventory'],
      ['assetType', 'Asset type #7 (name unavailable)'],
      ['title', 'Not configured'],
      ['description', 'None'],
      ['assetTag', 'Generated automatically'],
      ['category', 'None'],
      ['initialStatus', 'Status #4 (name unavailable)'],
      ['mappings', 'None'],
    ]);
    expect(rows('create_item', { workspace_id: 6, item_type_id: 7 }, data)).toEqual([
      ['workspace', 'Workspace #6 (name unavailable)'],
      ['itemType', 'Item type #7 (name unavailable)'],
      ['title', 'Not configured'],
      ['description', 'None'],
    ]);
  });

  it('treats omitted update-asset expectations as unrestricted rather than missing required selections', () => {
    expect(rows('update_asset', { source_field_id: 'linked_asset', field_mappings: [] })).toEqual([
      ['field', 'Assigned device'],
      ['assetSet', 'Any asset set (no expected-set constraint)'],
      ['assetType', 'Any asset type'],
      ['mappings', 'None'],
    ]);
  });

  it('omits source, body, header values and unsafe URL contents from every compact/detail string', () => {
    const node = {
      type: 'http_request',
      config: {
        url_template: '{{unsafe-secret-host}}/malformed',
        body: 'body-secret',
        headers: { Authorization: 'header-secret' },
      },
    };
    const http = buildNodePreview(node, data, t);
    const script = buildNodePreview(
      { type: 'execute_script', config: { source: 'return "script-secret";' } },
      data,
      t
    );
    const json = JSON.stringify([http, script]);
    for (const secret of ['unsafe-secret-host', 'body-secret', 'header-secret', 'script-secret'])
      expect(json).not.toContain(secret);
    expect(rows('ai_agent', { max_steps: 999 }).find(([key]) => key === 'maxSteps')).toEqual([
      'maxSteps',
      '50',
    ]);
  });
});
