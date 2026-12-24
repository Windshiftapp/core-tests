import { fireEvent, render, screen } from '@testing-library/svelte';
import { describe, expect, it, vi } from 'vitest';

import ConsentCard from './ConsentCard.svelte';

const scopeMeta = {
	'items:read': {
		scope: 'items:read',
		resource: 'items',
		resource_label: 'Items',
		action: 'read',
		label: 'Read items',
		description: 'Read work items, comments, attachments, and history.',
	},
	'items:write': {
		scope: 'items:write',
		resource: 'items',
		resource_label: 'Items',
		action: 'write',
		label: 'Create and update items',
		description: 'Create and update work items, comments, and attachments.',
	},
	'pages:read': {
		scope: 'pages:read',
		resource: 'pages',
		resource_label: 'Pages',
		action: 'read',
		label: 'Read pages',
		description: 'Read knowledge pages. Per-page ACLs still apply.',
	},
	'pages:delete': {
		scope: 'pages:delete',
		resource: 'pages',
		resource_label: 'Pages',
		action: 'delete',
		label: 'Archive pages',
		description: 'Archive knowledge pages.',
	},
	'time:read': {
		scope: 'time:read',
		resource: 'time',
		resource_label: 'Time tracking',
		action: 'read',
		label: 'Read time entries',
		description: 'Read worklogs, timers, and time projects you are a member of.',
	},
	'time:write': {
		scope: 'time:write',
		resource: 'time',
		resource_label: 'Time tracking',
		action: 'write',
		label: 'Log time',
		description: 'Create and edit worklogs, and start or stop timers.',
	},
	'tests:read': {
		scope: 'tests:read',
		resource: 'tests',
		resource_label: 'Test management',
		action: 'read',
		label: 'Read tests',
		description: 'Read test cases, sets, runs, and results.',
	},
	'tests:write': {
		scope: 'tests:write',
		resource: 'tests',
		resource_label: 'Test management',
		action: 'write',
		label: 'Manage tests',
		description: 'Create and update test cases, runs, and results.',
	},
};

function renderCard(props = {}) {
	render(ConsentCard, {
		title: 'Authorize test',
		scopes: Object.keys(scopeMeta),
		scopeMeta,
		onAllow: vi.fn(),
		onDeny: vi.fn(),
		...props,
	});
}

function scopeRows() {
	return screen.queryAllByTestId('consent-scope');
}

describe('ConsentCard permission summary', () => {
	it('summarizes a large request into collapsible resource groups', async () => {
		renderCard();

		// The request is summarized until the user asks for the detail.
		expect(scopeRows()).toHaveLength(0);
		expect(screen.getByTestId('consent-scope-summary')).toHaveTextContent(
			'8 permissions across 4 areas'
		);
		expect(screen.getByTestId('consent-scope-summary')).toHaveTextContent('write');
		expect(screen.getByTestId('consent-scope-summary')).toHaveTextContent('delete');

		await fireEvent.click(screen.getByTestId('consent-scopes-toggle'));

		const groups = screen.getAllByTestId('consent-scope-group');
		expect(groups).toHaveLength(4);
		expect(groups[0]).toHaveTextContent('Items');
		expect(groups[0]).toHaveTextContent('write');
		expect(groups[1]).toHaveTextContent('Pages');
		expect(groups[1]).toHaveTextContent('delete');
		expect(scopeRows()).toHaveLength(0);

		await fireEvent.click(groups[0]);
		const rows = scopeRows();
		expect(rows).toHaveLength(2);
		expect(rows[0]).toHaveTextContent('items:read');
		expect(rows[0]).toHaveTextContent('Read work items, comments, attachments, and history.');
		expect(rows[1]).toHaveTextContent('items:write');

		await fireEvent.click(screen.getByTestId('consent-scope-expand-all'));
		expect(scopeRows()).toHaveLength(8);

		await fireEvent.click(screen.getByTestId('consent-scope-expand-all'));
		expect(scopeRows()).toHaveLength(0);
	});

	it('keeps a small request fully visible without a review step', () => {
		renderCard({ scopes: ['items:read', 'pages:read'] });

		expect(scopeRows()).toHaveLength(2);
		expect(screen.getByText('items:read')).toBeInTheDocument();
		expect(screen.getByText('pages:read')).toBeInTheDocument();
	});

	it('aligns each scope with its own description instead of an inline dash', () => {
		renderCard({ scopes: ['items:read'] });

		const [row] = scopeRows();
		const code = row.querySelector('code');
		expect(code).toHaveTextContent('items:read');
		expect(code.className).toContain('whitespace-nowrap');
		expect(row.textContent).not.toContain('—');
		expect(row).toHaveTextContent('Read work items, comments, attachments, and history.');
	});

	it('still lists scopes the catalog does not describe', async () => {
		renderCard({ scopes: ['custom-thing:read'], scopeMeta: {} });

		expect(scopeRows()).toHaveLength(1);
		expect(screen.getByTestId('consent-scope-group')).toHaveTextContent('Custom thing');
		expect(screen.getByText('custom-thing:read')).toBeInTheDocument();
	});

	it('hides the review control when no scopes are requested', () => {
		renderCard({ scopes: [], scopeMeta: {} });

		expect(screen.queryByTestId('consent-scopes')).not.toBeInTheDocument();
	});
});
