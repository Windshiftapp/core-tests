import { cleanup, fireEvent, render, screen } from '@testing-library/svelte';
import { afterEach, describe, expect, it, vi } from 'vitest';

vi.mock('../../api/queryLanguage.js', () => ({
  queryLanguage: {
    getCatalog: vi.fn(async () => ({ fields: [] })),
    getValues: vi.fn(async () => []),
  },
}));

vi.mock('../../stores/i18n.svelte.js', () => ({ t: (key) => key }));

const { default: FilterBuilderModal } = await import('./FilterBuilderModal.svelte');

afterEach(cleanup);

const NULL_ROW = {
  field: { id: 'cf_Risk level', name: 'Risk level', type: 'select' },
  operator: 'IS NULL',
  value: '',
  values: [],
};

describe('FilterBuilderModal', () => {
  it('applies a filter whose only row uses a null operator', async () => {
    const onApply = vi.fn();
    render(FilterBuilderModal, {
      props: { isOpen: true, initialRows: [NULL_ROW], onApply },
    });

    const apply = await screen.findByTestId('dynamic-filter-apply');
    expect(apply).toBeEnabled();
    await fireEvent.click(apply);

    expect(onApply).toHaveBeenCalledWith([NULL_ROW]);
  });

  it('keeps apply and save disabled while a saved row needs repair', async () => {
    const onApply = vi.fn();
    const invalidRow = {
      field: {
        id: 'requestType',
        name: 'Request Type',
        type: 'text',
        completion: {
          operators: ['=', '!=', 'IN', 'NOT IN', 'IS NULL', 'IS NOT NULL'],
        },
      },
      operator: '~',
      value: 'Support',
      values: [],
      invalid: true,
      invalidReason: 'operator_unsupported',
    };
    render(FilterBuilderModal, {
      props: { isOpen: true, initialRows: [invalidRow], onApply },
    });

    expect(await screen.findByTestId('collection-dynamic-filter-0-invalid')).toBeInTheDocument();
    expect(screen.getByTestId('dynamic-filter-apply')).toBeDisabled();
    expect(screen.getByTestId('filter-builder-save-toggle')).toBeDisabled();
    await fireEvent.click(screen.getByTestId('dynamic-filter-apply'));
    expect(onApply).not.toHaveBeenCalled();
  });

  it('keeps apply disabled for a row that still needs a value', async () => {
    render(FilterBuilderModal, {
      props: {
        isOpen: true,
        initialRows: [{ ...NULL_ROW, operator: '=' }],
      },
    });

    expect(await screen.findByTestId('dynamic-filter-apply')).toBeDisabled();
  });

  it('keeps apply disabled when a repaired row still needs a value', async () => {
    const onApply = vi.fn();
    const completeRow = {
      field: {
        id: 'cfid_1',
        customFieldId: 1,
        type: 'number',
        name: 'Priority score',
        completion: { operators: ['='] },
      },
      operator: '=',
      value: '3',
      values: [],
      validationState: 'ok',
      invalid: false,
    };
    const incompleteRow = {
      field: {
        id: 'requestType',
        name: 'Request Type',
        type: 'text',
        completion: { operators: ['=', '!='] },
      },
      operator: '=',
      value: '',
      values: [],
      validationState: 'incomplete',
      invalid: true,
      invalidReason: 'value_required',
    };

    render(FilterBuilderModal, {
      props: { isOpen: true, initialRows: [completeRow, incompleteRow], onApply },
    });

    const apply = await screen.findByTestId('dynamic-filter-apply');
    expect(apply).toBeDisabled();
    await fireEvent.click(apply);
    expect(onApply).not.toHaveBeenCalled();
  });

  it('treats a false boolean operand as an active row', async () => {
    const onApply = vi.fn();
    render(FilterBuilderModal, {
      props: {
        isOpen: true,
        initialRows: [
          {
            field: { id: 'isTask', type: 'boolean', completion: { operators: ['=', '!='] } },
            operator: '=',
            value: false,
            values: [],
          },
        ],
        onApply,
      },
    });

    const apply = await screen.findByTestId('dynamic-filter-apply');
    expect(apply).toBeEnabled();
    await fireEvent.click(apply);
    expect(onApply).toHaveBeenCalledTimes(1);
  });
});
