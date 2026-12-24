import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/svelte';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { i18n } from '../../stores/i18n.svelte.js';
import ActionCanvasHarness from './ActionCanvasHarness.svelte';

vi.mock('@xyflow/svelte', async (importOriginal) => ({
  ...(await importOriginal()),
  Handle: (await import('../items/ItemDetailChildStub.svelte')).default,
  useUpdateNodeInternals: () => () => {},
}));

afterEach(cleanup);
beforeEach(async () => {
  await i18n.setLocale('en');
});

function show(nodeType, config, extra = {}) {
  return render(ActionCanvasHarness, { data: { nodeType, config, ...extra } });
}

describe('configured canvas regression contracts (C02–C08)', () => {
  it('C01 reacts to metadata arrival and denial without replacing configured identity', async () => {
    const data = { nodeType: 'set_status', config: { status_id: 7 } };
    const view = render(ActionCanvasHarness, {
      data,
      editorData: { statuses: { items: [], state: 'loading' } },
    });
    expect(screen.getByTestId('action-node-row-target')).toHaveTextContent(
      'Status #7 (loading name)'
    );
    await view.rerender({
      data,
      editorData: { statuses: { items: [{ id: 7, name: 'Current' }], state: 'ready' } },
    });
    expect(screen.getByTestId('action-node-row-target')).toHaveTextContent('Current');
    await view.rerender({ data, editorData: { statuses: { items: [], state: 'error' } } });
    expect(screen.getByTestId('action-node-row-target')).toHaveTextContent(
      'Status #7 (name unavailable)'
    );
    expect(data.config).toEqual({ status_id: 7 });
  });

  it('escapes configured text and exposes bounded safe detail on keyboard focus', async () => {
    const content = `<img src=x onerror="window.previewExecuted=true">${'x'.repeat(1500)}`;
    show('add_comment', { content });
    const row = screen.getByTestId('action-node-row-content');
    expect(row).toHaveTextContent('<img');
    expect(row.querySelector('img')).toBeNull();
    const trigger = row.querySelector('[tabindex="0"]');
    expect(trigger).toHaveClass('nodrag', 'nopan');
    await fireEvent.focus(trigger);
    const tooltip = await screen.findByTestId('tooltip');
    expect(tooltip.textContent.length).toBeLessThanOrEqual(1000);
    expect(tooltip).toHaveTextContent('[truncated]');
    expect(tooltip.querySelector('img')).toBeNull();
    expect(window.previewExecuted).toBeUndefined();
  });

  it('Escape dismisses a focused preview tooltip without reaching the editor cancel shortcut', async () => {
    const cancelShortcut = vi.fn();
    document.addEventListener('keydown', cancelShortcut);
    try {
      show('add_comment', { content: 'Configured content' });
      const value = screen.getByTestId('action-node-value-content');
      await fireEvent.focus(value);
      await screen.findByTestId('tooltip');
      await fireEvent.keyDown(value, { key: 'Escape' });
      await waitFor(() => expect(screen.queryByTestId('tooltip')).not.toBeInTheDocument());
      expect(cancelShortcut).not.toHaveBeenCalled();
    } finally {
      document.removeEventListener('keydown', cancelShortcut);
    }
  });

  it('never renders legacy raw Authorization values, HTTP body values or unsafe template URLs', async () => {
    show('http_request', {
      url_template: '{{secret-host}}/malformed',
      body: 'body-secret',
      headers: { Authorization: 'header-secret' },
    });
    const node = screen.getByTestId('action-node-http_request');
    for (const secret of ['secret-host', 'body-secret', 'header-secret'])
      expect(node).not.toHaveTextContent(secret);
    expect(screen.getByTestId('action-node-row-body')).toHaveTextContent(
      'Configured (text); contents hidden'
    );
    await fireEvent.focus(screen.getByTestId('action-node-value-headers'));
    const tooltip = await screen.findByTestId('tooltip');
    expect(tooltip).toHaveTextContent('Authorization');
    expect(tooltip).not.toHaveTextContent('header-secret');
  });

  it('resolves presentation labels again after a locale change', async () => {
    show('set_field', { field_name: 'title', value: 'Example' });
    expect(screen.getByTestId('action-node-row-field')).toHaveTextContent('Title');
    await i18n.setLocale('de');
    await waitFor(() =>
      expect(screen.getByTestId('action-node-row-field')).toHaveTextContent('Titel')
    );
  });

  it('shows unsupported types rather than a configure prompt or private config', () => {
    show('future_node', { private: 'hidden' });
    expect(screen.getByTestId('action-node-future_node')).toHaveTextContent(
      'Unsupported node type: future_node'
    );
    expect(screen.getByTestId('action-node-future_node')).not.toHaveTextContent('hidden');
  });
  it('C02 keeps an unresolved explicit target visible', () => {
    show('transition_item', { target: { mode: 'explicit', status_id: 7 } });
    expect(screen.getByTestId('action-node-transition_item')).toHaveTextContent('Status #7');
  });

  it('C03 shows a custom-field target with no column name', () => {
    show('set_field', {
      target: 'custom_field',
      custom_field_id: 8,
      field_name: '',
      field_display_name: 'Risk',
      value: 'High',
    });
    expect(screen.getByTestId('action-node-set_field')).toHaveTextContent('Risk');
    expect(screen.getByTestId('action-node-set_field')).toHaveTextContent('High');
  });

  it('C04 shows configured source without exposing it', () => {
    show('execute_script', { source: 'return "private-source";', output_variable: 'result' });
    expect(screen.getByTestId('action-node-execute_script')).toHaveTextContent('1 line');
    expect(screen.getByTestId('action-node-execute_script')).not.toHaveTextContent(
      'private-source'
    );
  });

  it('C05 shows unrestricted status endpoints', () => {
    show('trigger', {}, { triggerType: 'status_transition' });
    expect(screen.getByTestId('action-node-trigger')).toHaveTextContent('Any status');
  });

  it('C05 shows the completed-category constraint', () => {
    show('trigger', { to_status_category_completed: true }, { triggerType: 'status_transition' });
    expect(screen.getByTestId('action-node-trigger')).toHaveTextContent('Any completed status');
  });

  it.each(['descendants', 'ancestors', 'linked'])(
    'C06 omitted cross_workspace is same-workspace for %s',
    (relation) => {
      show('related_items', { relation });
      expect(screen.getByTestId('action-node-related_items')).toHaveTextContent('Same workspace');
    }
  );

  it.each([
    { recipients: ['assignee'] },
    { recipients: ['creator'] },
    { recipients: ['assignee', 'creator', '7'] },
  ])('C07 canonical recipients $recipients need no convenience field', ({ recipients }) => {
    show('notify_user', { recipients, message: 'Important update' });
    expect(screen.getByTestId('action-node-notify_user')).toHaveTextContent('Important update');
  });

  it('C08 switching to item_created does not display stale status constraints', async () => {
    const view = show('trigger', { from_status_id: 7 }, { triggerType: 'status_transition' });
    await view.rerender({
      data: { nodeType: 'trigger', config: { from_status_id: 7 }, triggerType: 'item_created' },
    });
    expect(screen.getByTestId('action-node-trigger')).not.toHaveTextContent('From:');
  });
});
