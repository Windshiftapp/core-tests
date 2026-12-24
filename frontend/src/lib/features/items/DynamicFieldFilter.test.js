import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/svelte';
import { afterEach, beforeAll, describe, expect, test, vi } from 'vitest';
import { customFields } from '../../api/configuration.js';
import { queryLanguage } from '../../api/queryLanguage.js';


beforeAll(() => {
  if (!Element.prototype.scrollIntoView) {
    Element.prototype.scrollIntoView = () => {};
  }
});

const { customFieldsGetAll, getCatalog, getValues } = vi.hoisted(() => {
  const customFieldsGetAll = vi.fn(async () => []);
  const getCatalog = vi.fn(async () => ({
  fields: [
    {
      name: 'key',
      label: 'key',
      aliases: [],
      value_type: 'string',
      operators: ['=', '!=', '~', 'IN', 'NOT IN', 'IS NULL', 'IS NOT NULL'],
    },
    {
      name: 'id',
      label: 'id',
      aliases: [],
      value_type: 'number',
      operators: ['=', '!=', '<', '<=', '>', '>=', 'IS NULL', 'IS NOT NULL'],
    },
    {
      name: 'parent',
      label: 'parent',
      aliases: ['parentId', 'parent_id'],
      value_type: 'number',
      operators: ['=', '!=', 'IN', 'NOT IN', 'IS NULL', 'IS NOT NULL'],
    },
    {
      name: 'label',
      label: 'label',
      aliases: ['labels'],
      value_type: 'string',
      operators: ['=', '!=', 'IN', 'NOT IN'],
      value_help: { source: 'labels', value_field: 'name' },
    },
    {
      name: 'assignee',
      label: 'assignee',
      aliases: ['assignee'],
      value_type: 'number',
      operators: ['=', '!=', 'IN', 'NOT IN', 'IS NULL', 'IS NOT NULL'],
      value_help: { source: 'users', value_field: 'id' },
    },
    {
      name: 'cfid_44',
      label: 'Approver groups',
      aliases: ['cf_Approver groups', 'custom.Approver groups'],
      field_type: 'multiselect',
      value_type: 'string',
      operators: ['=', '!=', 'IN', 'NOT IN', 'IS NULL', 'IS NOT NULL'],
      values: [
        { value: 1, label: 'Developers' },
        { value: 2, label: 'Operations approvers' },
      ],
    },
    {
      name: 'cfid_45',
      label: 'Risk level',
      aliases: ['cf_Risk level', 'custom.Risk level'],
      field_type: 'select',
      value_type: 'string',
      operators: ['=', '!=', 'IN', 'NOT IN', 'IS NULL', 'IS NOT NULL'],
      values: [
        { value: 1, label: 'Low' },
        { value: 2, label: 'High' },
      ],
    },
  ],
}));
  const getValues = vi.fn(async (valueHelp, query) => {
  if (valueHelp?.source === 'users') {
    return [
      { value: 7, label: 'John Doe', description: 'jdoe' },
      { value: 8, label: 'John Doe', description: 'john.doe' },
    ];
  }
  return query === 'front' ? [{ value: 'Frontend', label: 'Frontend' }] : [];
});

  return { customFieldsGetAll, getCatalog, getValues };
});

vi.mock('../../api/configuration.js', () => ({
  customFields: { getAll: customFieldsGetAll },
}))

vi.mock('../../api/queryLanguage.js', () => ({
  queryLanguage: { getCatalog, getValues },
}));

vi.mock('../../stores/i18n.svelte.js', () => ({
  t: (key) => key,
}));

const { default: DynamicFieldFilter } = await import('./DynamicFieldFilter.svelte');

afterEach(() => {
  cleanup();
  customFieldsGetAll.mockClear();
  getCatalog.mockClear();
  getValues.mockClear();
});

describe('DynamicFieldFilter value help', () => {
  test('searches centralized value help for a standard builder field', async () => {
    const onchange = vi.fn();
    render(DynamicFieldFilter, {
      props: {
        filter: {
          field: { id: 'labels', name: 'Labels', type: 'enum' },
          operator: '=',
          value: '',
          values: [],
        },
        testIdPrefix: 'labels-filter',
        onchange,
      },
    });

    const search = await screen.findByTestId('labels-filter-value-search');
    await fireEvent.click(search);
    await fireEvent.input(search, { target: { value: 'front' } });

    await waitFor(() =>
      expect(getValues).toHaveBeenCalledWith({ source: 'labels', value_field: 'name' }, 'front')
    );
    await fireEvent.click(await screen.findByTestId('labels-filter-value-option-Frontend'));
    expect(onchange).toHaveBeenLastCalledWith(expect.objectContaining({ value: 'Frontend' }));
  });

  test('searches and selects a custom multiselect option for equality', async () => {
    const onchange = vi.fn();
    render(DynamicFieldFilter, {
      props: {
        filter: {
          field: {
            id: 'cf_Approver groups',
            customFieldId: 44,
            name: 'Approver groups',
            type: 'multiselect',
            isCustom: true,
          },
          operator: '=',
          value: '',
          values: [],
        },
        testIdPrefix: 'approver-groups-filter',
        onchange,
      },
    });

    const search = await screen.findByTestId('approver-groups-filter-value-search');
    await fireEvent.click(search);
    await fireEvent.input(search, { target: { value: 'operations' } });
    await fireEvent.click(await screen.findByTestId('approver-groups-filter-value-option-2'));

    expect(onchange).toHaveBeenLastCalledWith(expect.objectContaining({ value: 2, values: [] }));
    expect(search).toHaveValue('Operations approvers');
    expect(getCatalog).toHaveBeenCalled();
    expect(customFieldsGetAll).not.toHaveBeenCalled();
  });

  test('keeps custom multiselect options searchable for IN', async () => {
    const onchange = vi.fn();
    render(DynamicFieldFilter, {
      props: {
        filter: {
          field: {
            id: 'cf_Approver groups',
            customFieldId: 44,
            name: 'Approver groups',
            type: 'multiselect',
            isCustom: true,
          },
          operator: 'IN',
          value: '',
          values: [],
        },
        testIdPrefix: 'approver-groups-multi-filter',
        onchange,
      },
    });

    const search = await screen.findByTestId('approver-groups-multi-filter-value-search');
    await fireEvent.click(search);
    await fireEvent.input(search, { target: { value: 'developers' } });
    await fireEvent.click(await screen.findByTestId('approver-groups-multi-filter-value-option-1'));

    await waitFor(() =>
      expect(onchange).toHaveBeenLastCalledWith(expect.objectContaining({ value: '', values: [1] }))
    );
  });

  test('offers catalog-only item fields such as Key in the filter picker', async () => {
    render(DynamicFieldFilter, {
      props: {
        filter: { field: null, operator: '=', value: '', values: [] },
        testIdPrefix: 'catalog-filter',
      },
    });

    await fireEvent.click(await screen.findByTestId('field-selector-trigger'));

    // These fields exist only in the backend QL catalog, not the curated
    // FieldSelector list (GH #328).
    expect(await screen.findByTestId('field-option-key')).toBeInTheDocument();
    expect(screen.getByTestId('field-option-id')).toBeInTheDocument();
    expect(screen.getByTestId('field-option-parent')).toBeInTheDocument();
  });

  test('shows the username on duplicate user value options', async () => {
    render(DynamicFieldFilter, {
      props: {
        filter: {
          field: { id: 'assignee', name: 'Assignee', type: 'user' },
          operator: '=',
          value: '',
          values: [],
        },
        testIdPrefix: 'assignee-filter',
        onchange: vi.fn(),
      },
    });

    const search = await screen.findByTestId('assignee-filter-value-search');
    await fireEvent.click(search);

    const first = await screen.findByTestId('assignee-filter-value-option-7');
    expect(first).toHaveTextContent('John Doe');
    expect(first).toHaveTextContent('jdoe');
    expect(screen.getByTestId('assignee-filter-value-option-8')).toHaveTextContent('john.doe');
  });

  test('searches and selects a custom single-select option', async () => {
    const onchange = vi.fn();
    render(DynamicFieldFilter, {
      props: {
        filter: {
          field: {
            id: 'cf_Risk level',
            customFieldId: 45,
            name: 'Risk level',
            type: 'select',
            isCustom: true,
          },
          operator: '=',
          value: '',
          values: [],
        },
        testIdPrefix: 'risk-level-filter',
        onchange,
      },
    });

    const search = await screen.findByTestId('risk-level-filter-value-search');
    await fireEvent.click(search);
    await fireEvent.input(search, { target: { value: 'high' } });
    await fireEvent.click(await screen.findByTestId('risk-level-filter-value-option-2'));

    expect(onchange).toHaveBeenLastCalledWith(expect.objectContaining({ value: 2, values: [] }));
  });

  test('lists custom fields that share a name without duplicate option keys', async () => {
    getCatalog.mockResolvedValueOnce({
      fields: [
        {
          name: 'cfid_50',
          label: 'Duplicate',
          field_type: 'text',
          value_type: 'string',
          aliases: ['cf_Duplicate', 'custom.Duplicate'],
          operators: ['=', '!=', '~', 'IS NULL', 'IS NOT NULL'],
        },
        {
          name: 'cfid_51',
          label: 'Duplicate',
          field_type: 'text',
          value_type: 'string',
          aliases: ['cf_Duplicate', 'custom.Duplicate'],
          operators: ['=', '!=', '~', 'IS NULL', 'IS NOT NULL'],
        },
      ],
    });

    render(DynamicFieldFilter, {
      props: {
        filter: { field: null, operator: '=', value: '', values: [] },
        testIdPrefix: 'duplicate-name-filter',
      },
    });

    await fireEvent.click(await screen.findByTestId('field-selector-trigger'));

    expect(await screen.findByTestId('field-option-cfid_50')).toBeInTheDocument();
    expect(await screen.findByTestId('field-option-cfid_51')).toBeInTheDocument();
  });
});

describe('DynamicFieldFilter catalog operators', () => {
  const requestTypeField = {
    id: 'requestType',
    name: 'Request Type',
    type: 'text',
    completion: {
      name: 'requestType',
      operators: ['=', '!=', 'IN', 'NOT IN', 'IS NULL', 'IS NOT NULL'],
    },
  };

  test('keeps an unsupported saved operator visible for repair', async () => {
    const onchange = vi.fn();
    render(DynamicFieldFilter, {
      props: {
        filter: {
          field: requestTypeField,
          operator: '~',
          value: 'Support',
          values: [],
          invalid: true,
          invalidReason: 'operator_unsupported',
        },
        testIdPrefix: 'request-type-filter',
        onchange,
      },
    });

    const invalidNotice = await screen.findByTestId('request-type-filter-invalid');
    expect(invalidNotice).toHaveTextContent('collections.savedFilterOperatorUnsupported');
    expect(onchange).not.toHaveBeenCalled();
  });

  test('shows a missing saved field as unavailable for replacement', async () => {
    render(DynamicFieldFilter, {
      props: {
        filter: {
          field: { id: 'cfid_42', customFieldId: 42, name: 'Status', type: 'enum' },
          operator: '=',
          value: 'Ready',
          values: [],
          fieldUnavailable: true,
          invalid: true,
          invalidReason: 'field_unavailable',
        },
        testIdPrefix: 'missing-field-filter',
      },
    });

    expect(await screen.findByTestId('missing-field-filter-invalid')).toHaveTextContent(
      'collections.savedFilterFieldUnavailable'
    );
    expect(screen.getByTestId('field-selector-value')).toHaveTextContent(
      'Status (collections.unavailable)'
    );
  });

  test('keeps an operator the QL catalog supports', async () => {
    const onchange = vi.fn();
    render(DynamicFieldFilter, {
      props: {
        filter: {
          field: {
            id: 'title',
            name: 'Title',
            type: 'text',
            completion: {
              name: 'title',
              operators: ['=', '!=', '~', 'IN', 'NOT IN', 'IS NULL', 'IS NOT NULL'],
            },
          },
          operator: '~',
          value: 'login',
          values: [],
        },
        onchange,
      },
    });

    await Promise.resolve();
    expect(onchange).not.toHaveBeenCalled();
  });

  test('re-picking the same operator does not certify a value that needs repair', async () => {
    const onchange = vi.fn();
    render(DynamicFieldFilter, {
      props: {
        filter: {
          field: {
            id: 'projectId',
            name: 'Project ID',
            type: 'enum',
            valueType: 'number',
            completion: { operators: ['=', '!='] },
          },
          operator: '=',
          value: '7',
          values: [],
          needsValueRepair: true,
          invalidReason: 'value_type_changed',
          invalid: true,
        },
        testIdPrefix: 'project-filter',
        onchange,
      },
    });

    const operator = await screen.findByTestId('project-filter-operator');
    await fireEvent.click(within(operator).getByRole('combobox'));
    const options = await screen.findAllByText('equals');
    await fireEvent.click(options[options.length - 1]);

    await waitFor(() =>
      expect(onchange).toHaveBeenLastCalledWith(
        expect.objectContaining({ invalid: true, invalidReason: 'value_type_changed' })
      )
    );
  });

  test('marks a freshly selected field incomplete until it has a value', async () => {
    const onchange = vi.fn();
    render(DynamicFieldFilter, {
      props: {
        filter: { field: null, operator: '=', value: '', values: [] },
        testIdPrefix: 'incomplete-filter',
        onchange,
      },
    });

    await fireEvent.click(await screen.findByTestId('field-selector-trigger'));
    await fireEvent.click(await screen.findByTestId('field-option-key'));

    await waitFor(() =>
      expect(onchange).toHaveBeenLastCalledWith(
        expect.objectContaining({
          invalid: true,
          invalidReason: 'value_required',
          validationState: 'incomplete',
        })
      )
    );
  });

  test('uses a text pattern for contains on a user field', async () => {
    render(DynamicFieldFilter, {
      props: {
        filter: {
          field: { id: 'assignee', name: 'Assignee', type: 'user' },
          operator: '~',
          value: '',
          values: [],
        },
        testIdPrefix: 'assignee-contains',
        onchange: vi.fn(),
      },
    });

    await Promise.resolve();
    expect(screen.queryByTestId('assignee-contains-value-search')).not.toBeInTheDocument();
    expect(screen.getByText('Enter value...')).toBeInTheDocument();
  });
});
