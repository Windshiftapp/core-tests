import { describe, expect, it } from 'vitest';
import { createActionFlowStore } from './createActionFlowStore.svelte.js';

function notifyStore() {
  return createActionFlowStore({
    defaultTrigger: 'asset_created',
    nodeConfigDefaults: {
      notify_user: {
        recipient_type: 'specific',
        recipients: [],
        message: 'Asset changed',
      },
    },
  });
}

function actionWithNotifyConfig(config) {
  return {
    id: 7,
    trigger_type: 'asset_created',
    trigger_config: '{}',
    nodes: [
      {
        id: 11,
        node_type: 'trigger',
        node_config: '{}',
        position_x: 0,
        position_y: 0,
      },
      {
        id: 12,
        node_type: 'notify_user',
        node_config: JSON.stringify(config),
        position_x: 200,
        position_y: 0,
      },
    ],
    edges: [],
  };
}

describe('createActionFlowStore notify-user config', () => {
  it('keeps graph identities, unknown config, handles and existing save normalization unchanged', () => {
    const store = notifyStore();
    const action = {
      ...actionWithNotifyConfig({ user_id: 23, message: 'Legacy' }),
      nodes: [
        { id: 11, node_type: 'trigger', node_config: '{}', position_x: 0, position_y: 0 },
        {
          id: 12,
          node_type: 'http_request',
          node_config: '{"output_field":" response ","capability_id":null,"headers":{}}',
          position_x: 200,
          position_y: 50,
        },
        {
          id: 13,
          node_type: 'future_node',
          node_config: '{"nested":{"opaque":false}}',
          position_x: 400,
          position_y: 50,
        },
      ],
      edges: [
        {
          id: 21,
          source_node_id: 11,
          target_node_id: 13,
          edge_type: 'true',
          source_handle: 'true',
          target_handle: 'input',
        },
      ],
    };
    store.init(action);
    store.selectNode('node-13');
    const expected = {
      ...action,
      triggers: [
        { position: 0, trigger_type: 'asset_created', trigger_config: '{}' },
      ],
      nodes: action.nodes.map((node) => ({
        ...node,
        action_id: 7,
        node_config: node.id === 12 ? '{"output_field":"response"}' : node.node_config,
      })),
      edges: [
        {
          id: 1,
          action_id: 7,
          source_node_id: 11,
          target_node_id: 13,
          edge_type: 'true',
          source_handle: 'true',
          target_handle: 'input',
        },
      ],
    };
    expect(store.toApiFormat()).toEqual(expected);
    store.toggleDirection();
    expect(store.toApiFormat()).toEqual(expected);
    expect(store.selectedNodeId).toBe('node-13');
    expect(store.nodes[0].deletable).toBe(false);
    for (const node of store.nodes) {
      expect(node.data).not.toHaveProperty('flowStore');
      expect(node.data).not.toHaveProperty('statuses');
    }
  });
  it('persists one or many recipients using the shared recipients schema', () => {
    const store = notifyStore();
    store.init(
      actionWithNotifyConfig({
        recipient_type: 'specific',
        recipients: ['21'],
        message: 'Review it',
      })
    );

    const notifyNode = store.nodes.find((node) => node.type === 'notify_user');
    store.updateNodeConfig(notifyNode.id, { recipients: ['21', '22'] });

    const saved = store.toApiFormat();
    const config = JSON.parse(
      saved.nodes.find((node) => node.node_type === 'notify_user').node_config
    );
    expect(config).toMatchObject({
      recipient_type: 'specific',
      recipients: ['21', '22'],
      message: 'Review it',
    });
    expect(config).not.toHaveProperty('user_id');
  });

  it('migrates legacy asset user_id config when loading and saving', () => {
    const store = notifyStore();
    store.init(actionWithNotifyConfig({ user_id: 23, message: 'Legacy' }));

    const notifyNode = store.nodes.find((node) => node.type === 'notify_user');
    expect(notifyNode.data.config).toMatchObject({
      recipient_type: 'specific',
      recipients: ['23'],
    });

    const saved = store.toApiFormat();
    const config = JSON.parse(
      saved.nodes.find((node) => node.node_type === 'notify_user').node_config
    );
    expect(config.recipients).toEqual(['23']);
    expect(config).not.toHaveProperty('user_id');
  });

  it('keeps an empty specific-recipient selection empty', () => {
    const store = notifyStore();
    store.init(
      actionWithNotifyConfig({
        recipient_type: 'specific',
        recipients: [],
        message: 'Nobody',
      })
    );

    const saved = store.toApiFormat();
    const config = JSON.parse(
      saved.nodes.find((node) => node.node_type === 'notify_user').node_config
    );
    expect(config.recipient_type).toBe('specific');
    expect(config.recipients).toEqual([]);
  });
});

describe('createActionFlowStore multi-trigger actions', () => {
  function multiTriggerStore() {
    return createActionFlowStore({
      defaultTrigger: 'status_transition',
      nodeConfigDefaults: {},
    });
  }

  function actionWithTriggers(triggers) {
    return {
      id: 4,
      trigger_type: triggers[0].trigger_type,
      trigger_config: triggers[0].trigger_config ?? '{}',
      triggers,
      nodes: [
        { id: 1, node_type: 'trigger', node_config: '{}', position_x: 0, position_y: 0 },
      ],
      edges: [],
    };
  }

  it('loads an ordered trigger list and mirrors the primary into the legacy columns', () => {
    const store = multiTriggerStore();
    store.init(
      actionWithTriggers([
        { trigger_type: 'scm_pr_linked', trigger_config: '{}' },
        {
          trigger_type: 'scm_pr_head_updated',
          trigger_config: '{"repository_full_name":"acme/widgets"}',
        },
      ])
    );

    expect(store.triggers).toHaveLength(2);
    expect(store.triggers[1].config).toEqual({ repository_full_name: 'acme/widgets' });

    const saved = store.toApiFormat();
    expect(saved.trigger_type).toBe('scm_pr_linked');
    expect(saved.trigger_config).toBe('{}');
    expect(saved.triggers).toEqual([
      { position: 0, trigger_type: 'scm_pr_linked', trigger_config: '{}' },
      {
        position: 1,
        trigger_type: 'scm_pr_head_updated',
        trigger_config: '{"repository_full_name":"acme/widgets"}',
      },
    ]);
  });

  it('falls back to the legacy single trigger when no list is present', () => {
    const store = multiTriggerStore();
    store.init({ id: 5, trigger_type: 'manual', trigger_config: '{}', nodes: [], edges: [] });
    expect(store.triggers).toEqual([{ trigger_type: 'manual', config: {} }]);
    const saved = store.toApiFormat();
    expect(saved.triggers).toEqual([
      { position: 0, trigger_type: 'manual', trigger_config: '{}' },
    ]);
  });

  it('adds, edits, and removes triggers while keeping the primary mirror current', () => {
    const store = multiTriggerStore();
    store.init(actionWithTriggers([{ trigger_type: 'manual', trigger_config: '{}' }]));

    store.addTrigger('item_created');
    store.updateTriggerConfig(1, { item_type_id: 3 });
    store.setTriggerType(1, 'item_updated');
    expect(store.triggers).toHaveLength(2);
    expect(store.triggers[1]).toMatchObject({
      trigger_type: 'item_updated',
      config: { item_type_id: 3 },
    });

    store.removeTrigger(0);
    expect(store.triggers).toHaveLength(1);
    expect(store.triggerType).toBe('item_updated');

    const saved = store.toApiFormat();
    expect(saved.trigger_type).toBe('item_updated');
    expect(saved.triggers).toEqual([
      { position: 0, trigger_type: 'item_updated', trigger_config: '{"item_type_id":3}' },
    ]);
  });
});
