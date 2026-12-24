import { cleanup, fireEvent, render, screen } from '@testing-library/svelte';
import { afterEach, beforeAll, describe, expect, test, vi } from 'vitest';

beforeAll(() => {
	if (!Element.prototype.scrollIntoView) {
		Element.prototype.scrollIntoView = () => {};
	}
});

const { getCatalog } = vi.hoisted(() => {
	const getCatalog = vi.fn(async () => ({
		fields: [
			{
				name: 'key',
				label: 'Key',
				aliases: [],
				value_type: 'string',
				operators: ['=', '!=', '~', 'IN', 'NOT IN', 'IS NULL', 'IS NOT NULL'],
			},
			{
				name: 'creator',
				label: 'creator',
				aliases: ['creatorId', 'creator_id'],
				value_type: 'number',
				operators: ['=', '!=', 'IN', 'NOT IN', 'IS NULL', 'IS NOT NULL'],
			},
			{
				name: 'reporter',
				label: 'reporter',
				aliases: ['reporterId', 'reporter_id'],
				value_type: 'number',
				operators: ['=', '!=', 'IN', 'NOT IN', 'IS NULL', 'IS NOT NULL'],
			},
			{
				name: 'status',
				label: 'status',
				aliases: ['statusId', 'status_id'],
				value_type: 'string',
				operators: ['=', '!=', 'IN', 'NOT IN', 'IS NULL', 'IS NOT NULL'],
			},
			{
				name: 'statusId',
				label: 'statusId',
				aliases: ['status_id'],
				value_type: 'number',
				operators: ['=', '!=', '<', '<=', '>', '>=', 'IN', 'NOT IN', 'IS NULL', 'IS NOT NULL'],
			},
			{
				name: 'requestType',
				label: 'requestType',
				aliases: ['request_type'],
				value_type: 'string',
				operators: ['=', '!=', 'IN', 'NOT IN', 'IS NULL', 'IS NOT NULL'],
			},
			{
				name: 'projectId',
				label: 'projectId',
				aliases: ['project_id'],
				value_type: 'number',
				operators: ['=', '!=', 'IN', 'NOT IN', 'IS NULL', 'IS NOT NULL'],
				value_help: { source: 'projects', value_field: 'id' },
			},
			{
				name: 'cfid_9',
				label: 'Approver',
				aliases: ['cf_Approver'],
				field_type: 'select',
				value_type: 'string',
				operators: ['=', '!=', 'IN', 'NOT IN'],
				values: [{ value: 1, label: 'Team lead' }],
			},
		],
	}));
	return { getCatalog };
});

vi.mock('../api/queryLanguage.js', () => ({
	queryLanguage: { getCatalog },
}));

vi.mock('../stores/i18n.svelte.js', () => ({
	t: (key) => {
		if (key.startsWith('pickers.fields.')) {
			return { name: key.split('.').pop(), description: '' };
		}
		return key;
	},
}));

import { QLBuilder } from '../utils/ql.js';

const { default: FieldSelector } = await import('./FieldSelector.svelte');

afterEach(() => {
	cleanup();
	getCatalog.mockClear();
});

async function openPicker(props = {}) {
	render(FieldSelector, { props });
	await fireEvent.click(screen.getByTestId('field-selector-trigger'));
	await screen.findByTestId('field-selector-menu');
}

describe('FieldSelector context capabilities', () => {
	test('offers only writable fields in the Set Field context', async () => {
		await openPicker({ context: 'action-write' });

		expect(screen.queryByTestId('field-option-due_date')).toBeInTheDocument();
		expect(screen.queryByTestId('field-option-estimate')).toBeInTheDocument();
		expect(screen.queryByTestId('field-option-status')).toBeInTheDocument();

		for (const id of [
			'created_at',
			'updated_at',
			'time_in_status',
			'sla',
			'labels',
			'item_type',
			'open_child_count',
		]) {
			expect(screen.queryByTestId(`field-option-${id}`), id).not.toBeInTheDocument();
		}
	});

	test('offers condition-only aggregates and read-only name fields', async () => {
		await openPicker({ context: 'action-condition' });

		expect(screen.queryByTestId('field-option-open_child_count')).toBeInTheDocument();
		expect(screen.queryByTestId('field-option-open_descendant_count')).toBeInTheDocument();
		expect(screen.queryByTestId('field-option-item_type')).toBeInTheDocument();
		expect(screen.queryByTestId('field-option-created_at')).not.toBeInTheDocument();
		expect(screen.queryByTestId('field-option-updated_at')).not.toBeInTheDocument();
	});

	test('offers item-updated trigger fields without write-only gaps', async () => {
		await openPicker({ context: 'action-trigger' });

		expect(screen.queryByTestId('field-option-due_date')).toBeInTheDocument();
		expect(screen.queryByTestId('field-option-labels')).toBeInTheDocument();
		expect(screen.queryByTestId('field-option-created_at')).not.toBeInTheDocument();
		expect(screen.queryByTestId('field-option-time_in_status')).not.toBeInTheDocument();
		// Status changes dispatch as status_transition, not item_updated.
		expect(screen.queryByTestId('field-option-status')).not.toBeInTheDocument();
	});

	test('sources QL filter choices from the backend catalog', async () => {
		await openPicker({ context: 'ql-filter' });

		// Backend catalog fields are offered…
		expect(screen.queryByTestId('field-option-key')).toBeInTheDocument();
		expect(screen.queryByTestId('field-option-cfid_9')).toBeInTheDocument();
		// …and built-in fields the backend does not advertise are not.
		expect(screen.queryByTestId('field-option-due_date')).not.toBeInTheDocument();
		expect(screen.queryByTestId('field-option-open_child_count')).not.toBeInTheDocument();
	});

	test('serializes a value-help ID from the catalog value type', async () => {
		const onSelect = vi.fn();
		render(FieldSelector, { props: { context: 'ql-filter', onSelect } });
		await fireEvent.click(screen.getByTestId('field-selector-trigger'));
		await screen.findByTestId('field-selector-menu');

		await fireEvent.click(screen.queryByTestId('field-option-projectId'));
		const selected = onSelect.mock.calls[0][0];

		expect(selected.valueType).toBe('number');
		expect(
			QLBuilder.buildFieldCondition({ field: selected, operator: '=', value: 7, values: [] })
		).toBe('`projectId` = 7');
	});

	test('keeps distinct QL labels for fields that share a built-in alias', async () => {
		await openPicker({ context: 'ql-filter' });

		expect(screen.queryByTestId('field-option-creator')).toHaveTextContent('Creator');
		expect(screen.queryByTestId('field-option-reporter')).toHaveTextContent('Reporter');
		expect(screen.queryByTestId('field-option-status')).toHaveTextContent('Status');
		expect(screen.queryByTestId('field-option-statusId')).toHaveTextContent('Status ID');
		expect(screen.queryByTestId('field-option-requestType')).toHaveTextContent('Request Type');
	});
});
