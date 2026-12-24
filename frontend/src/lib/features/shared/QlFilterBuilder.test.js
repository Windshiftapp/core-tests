import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/svelte';
import { afterEach, describe, expect, test, vi } from 'vitest';
import { queryLanguage } from '../../api/queryLanguage.js';

const catalog = {
  logical_operators: ['AND'],
  fields: [
    {
      name: 'cfid_1',
      label: 'Priority score',
      field_type: 'number',
      aliases: ['cf_priority_score'],
      operators: ['='],
    },
    {
      name: 'requestType',
      label: 'requestType',
      aliases: ['request_type'],
      value_type: 'string',
      operators: ['=', '!=', 'IN', 'NOT IN', 'IS NULL', 'IS NOT NULL'],
    },
  ],
};

vi.mock('../../api/queryLanguage.js', () => ({
  queryLanguage: {
        getCatalog: vi.fn(async () => catalog),
        getValues: vi.fn(async () => []),
      },
}));

vi.mock('../../stores/i18n.svelte.js', () => ({
  t: (key) => key,
}));

const { default: QlFilterBuilder } = await import('./QlFilterBuilder.svelte');

afterEach(cleanup);

const completeFilter = {
  field: { id: 'cf_priority_score', customFieldId: 1, type: 'number', name: 'Priority score' },
  operator: '=',
  value: '3',
  values: [],
};

describe('QlFilterBuilder', () => {
  test('emits the built QL and clears filter_state when switching to raw mode', async () => {
    const onchange = vi.fn();
    render(QlFilterBuilder, {
      props: {
        filterState: JSON.stringify({ dynamicFields: [completeFilter] }),
        completionCatalog: catalog,
        onchange,
      },
    });

    await waitFor(() => expect(screen.getByTestId('ql-filter-builder-row-0')).toBeInTheDocument());
    await fireEvent.click(screen.getByTestId('ql-filter-builder-mode-raw'));

    const last = onchange.mock.calls.at(-1)[0];
    expect(last.mode).toBe('raw');
    expect(last.ql_query).toBe('`cfid_1` = 3');
    expect(last.filter_state).toBeNull();
  });

  test('resolves a saved row against the current catalog before offering operators', async () => {
    const onchange = vi.fn();
    const staleField = {
      id: 'requestType',
      name: 'Request Type',
      type: 'text',
      completion: {
        name: 'requestType',
        label: 'Request Type',
        operators: ['=', '!=', '~', 'IN', 'NOT IN', 'IS NULL', 'IS NOT NULL'],
      },
    };
    render(QlFilterBuilder, {
      props: {
        filterState: JSON.stringify({
          dynamicFields: [{ field: staleField, operator: '~', value: 'Support', values: [] }],
        }),
        completionCatalog: catalog,
        onchange,
      },
    });

    await waitFor(() => expect(onchange).toHaveBeenCalled());
    const last = onchange.mock.calls.at(-1)[0];
    const rows = JSON.parse(last.filter_state).dynamicFields;

    expect(rows[0].field.completion.operators).not.toContain('~');
    expect(rows[0].operator).toBe('~');
    expect(rows[0].invalid).toBe(true);
    expect(last.ql_query).toBe('`requestType` ~ "Support"');
    expect(last.invalid).toBe(true);
  });

  test('blocks edits until saved rows finish loading', async () => {
    let resolveCatalog;
    const pendingCatalog = new Promise((resolve) => {
      resolveCatalog = resolve;
    });
    queryLanguage.getCatalog.mockReturnValueOnce(pendingCatalog);
    const onchange = vi.fn();
    const staleField = {
      id: 'requestType',
      name: 'Request Type',
      type: 'text',
      completion: {
        name: 'requestType',
        label: 'Request Type',
        operators: ['=', '!=', '~', 'IN', 'NOT IN', 'IS NULL', 'IS NOT NULL'],
      },
    };

    render(QlFilterBuilder, {
      props: {
        filterState: JSON.stringify({
          dynamicFields: [{ field: staleField, operator: '~', value: 'Support', values: [] }],
        }),
        onchange,
      },
    });

    const add = screen.getByTestId('ql-filter-builder-add');
    expect(add).toBeDisabled();
    await fireEvent.click(add);
    expect(onchange).not.toHaveBeenCalled();

    resolveCatalog(catalog);
    await waitFor(() => expect(onchange).toHaveBeenCalled());

    const last = onchange.mock.calls.at(-1)[0];
    expect(last.ql_query).toBe('`requestType` ~ "Support"');
    expect(last.invalid).toBe(true);
    await waitFor(() => expect(screen.getByTestId('ql-filter-builder-add')).not.toBeDisabled());
  });

  test('ignores a catalog response after teardown', async () => {
    let resolveCatalog;
    const pendingCatalog = new Promise((resolve) => {
      resolveCatalog = resolve;
    });
    queryLanguage.getCatalog.mockReturnValueOnce(pendingCatalog);
    const onchange = vi.fn();
    const { unmount } = render(QlFilterBuilder, {
      props: {
        filterState: JSON.stringify({
          dynamicFields: [
            {
              field: {
                id: 'requestType',
                name: 'Request Type',
                type: 'text',
                completion: {
                  name: 'requestType',
                  label: 'Request Type',
                  operators: ['=', '!=', '~', 'IN', 'NOT IN', 'IS NULL', 'IS NOT NULL'],
                },
              },
              operator: '~',
              value: 'Support',
              values: [],
            },
          ],
        }),
        onchange,
      },
    });

    unmount();
    resolveCatalog(catalog);
    await Promise.resolve();
    await Promise.resolve();

    expect(onchange).not.toHaveBeenCalled();
  });

  test('hydrates a raw custom-field QL back into builder rows', async () => {
    render(QlFilterBuilder, {
      props: {
        qlQuery: 'cf_priority_score = 3',
        completionCatalog: catalog,
      },
    });

    await waitFor(() => expect(screen.getByTestId('ql-filter-builder-row-0')).toBeInTheDocument());
    expect(screen.getByTestId('ql-filter-builder-mode-builder')).toHaveAttribute(
      'aria-selected',
      'true'
    );
  });

  test('keeps raw mode and warns when the QL cannot be rebuilt', async () => {
    render(QlFilterBuilder, {
      props: {
        qlQuery: 'statusCompleted = false',
        completionCatalog: catalog,
      },
    });

    await waitFor(() => expect(screen.getByTestId('ql-filter-builder-raw')).toBeInTheDocument());
    expect(screen.getByTestId('ql-filter-builder-mode-raw')).toHaveAttribute(
      'aria-selected',
      'true'
    );
    expect(screen.getByTestId('ql-filter-builder-hydration-failed')).toBeInTheDocument();
  });

  test('emits the remaining filter_state when a row is removed', async () => {
    const onchange = vi.fn();
    render(QlFilterBuilder, {
      props: {
        filterState: JSON.stringify({ dynamicFields: [completeFilter] }),
        completionCatalog: catalog,
        onchange,
      },
    });

    await waitFor(() =>
      expect(screen.getByTestId('ql-filter-builder-remove-0')).toBeInTheDocument()
    );
    await fireEvent.click(screen.getByTestId('ql-filter-builder-remove-0'));

    const last = onchange.mock.calls.at(-1)[0];
    expect(last.mode).toBe('builder');
    expect(last.ql_query).toBe('');
    expect(JSON.parse(last.filter_state)).toEqual({ dynamicFields: [] });
  });

  test('adds an empty builder row and emits the new filter_state', async () => {
    const onchange = vi.fn();
    render(QlFilterBuilder, {
      props: { completionCatalog: catalog, onchange },
    });

    await fireEvent.click(screen.getByTestId('ql-filter-builder-add'));
    expect(screen.getByTestId('ql-filter-builder-row-0')).toBeInTheDocument();
    const last = onchange.mock.calls.at(-1)[0];
    expect(JSON.parse(last.filter_state).dynamicFields).toHaveLength(1);
  });

  test('blocks and offers retry when the catalog fails to load', async () => {
    queryLanguage.getCatalog.mockRejectedValueOnce(new Error('offline'));
    const onchange = vi.fn();
    const staleField = {
      id: 'requestType',
      name: 'Request Type',
      type: 'text',
      completion: {
        name: 'requestType',
        label: 'Request Type',
        operators: ['=', '!=', '~', 'IN', 'NOT IN', 'IS NULL', 'IS NOT NULL'],
      },
    };
    render(QlFilterBuilder, {
      props: {
        filterState: JSON.stringify({
          dynamicFields: [{ field: staleField, operator: '=', value: 'Support', values: [] }],
        }),
        onchange,
      },
    });

    await waitFor(() => expect(onchange).toHaveBeenCalled());
    const failed = onchange.mock.calls.at(-1)[0];
    expect(failed.validationPending).toBe(true);
    expect(failed.invalid).toBe(true);
    expect(await screen.findByTestId('ql-filter-builder-validation-retry')).toBeInTheDocument();

    await fireEvent.click(screen.getByTestId('ql-filter-builder-validation-retry'));
    await waitFor(() => {
      const latest = onchange.mock.calls.at(-1)[0];
      expect(latest.validationPending).toBe(false);
    });
    const recovered = onchange.mock.calls.at(-1)[0];
    expect(recovered.invalid).toBe(false);
  });
});
