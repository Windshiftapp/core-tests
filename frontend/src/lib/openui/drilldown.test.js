import { describe, expect, it } from 'vitest';

import { combineCql, groupFilterCql, groupSearchLinks, searchHref } from './drilldown.js';

describe('searchHref', () => {
	it('encodes the CQL in the raw search parameter', () => {
		expect(searchHref('priority = "High"')).toBe(
			`/search?raw=${encodeURIComponent('priority = "High"')}`,
		);
	});

	it('links to an unfiltered search when the query is empty', () => {
		expect(searchHref('   ')).toBe('/search');
		expect(searchHref()).toBe('/search');
	});
});

describe('combineCql', () => {
	it('returns a single expression unchanged', () => {
		expect(combineCql('', 'status = "Open"')).toBe('status = "Open"');
	});

	it('parenthesizes every part so an OR keeps its scope', () => {
		expect(combineCql('status = "Open" OR status = "New"', 'priority = "High"')).toBe(
			'(status = "Open" OR status = "New") AND (priority = "High")',
		);
	});
});

describe('groupFilterCql', () => {
	it('derives a filter from a plain row field', () => {
		expect(
			groupFilterCql({ query: 'assignee IS NULL', groupBy: 'priority', label: 'High' }),
		).toBe('(assignee IS NULL) AND (priority = "High")');
	});

	it('maps the unknown status group to a null check plus the literal name', () => {
		expect(groupFilterCql({ query: '', groupBy: 'status', label: 'Unknown' })).toBe(
			'(status IS NULL OR status = "Unknown")',
		);
	});

	it('keeps the unassigned group null-only for a field with row ids', () => {
		expect(groupFilterCql({ query: '', groupBy: 'assignee', label: 'Unknown' })).toBe(
			'assignee IS NULL',
		);
	});

	it('refuses to split groups CQL compares case-insensitively', () => {
		const rows = [{ status: 'Review' }, { status: 'REVIEW' }, { status: 'Open' }];
		expect(groupFilterCql({ query: '', groupBy: 'status', label: 'Review', rows })).toBeNull();
		expect(groupFilterCql({ query: '', groupBy: 'status', label: 'Open', rows })).toBe(
			'status = "Open"',
		);
	});

	it('escapes quotes and backslashes in the label', () => {
		expect(groupFilterCql({ query: '', groupBy: 'status', label: 'A "B\\C' })).toBe(
			'status = "A \\"B\\\\C"',
		);
	});

	it('matches a person or workspace by id when the rows carry one', () => {
		const rows = [
			{ assignee: 'Ada', assignee_id: 5 },
			{ assignee: 'Ada', assignee_id: 5 },
			{ assignee: 'Ada', assignee_id: 9 },
			{ assignee: 'Bob', assignee_id: 7 },
		];
		expect(
			groupFilterCql({ query: 'status_completed = false', groupBy: 'assignee', label: 'Ada', rows }),
		).toBe('(status_completed = false) AND (assigneeId IN (5, 9))');
	});

	it('matches a workspace by id so a key cannot collide with its name', () => {
		const rows = [
			{ workspace: 'OPS', workspace_id: 2 },
			{ workspace: 'OPS', workspace_id: 3 },
			{ workspace: 'DEV', workspace_id: 4 },
		];
		expect(groupFilterCql({ query: '', groupBy: 'workspace', label: 'OPS', rows })).toBe(
			'workspaceId IN (2, 3)',
		);
	});

	it('falls back to the display value when the row sample has no ids', () => {
		expect(
			groupFilterCql({
				query: '',
				groupBy: 'workspace',
				label: 'OPS',
				rows: [{ workspace: 'OPS' }],
			}),
		).toBe('workspace = "OPS"');
	});

	it('includes a real value named Unknown in the unknown bucket', () => {
		const rows = [
			{ assignee: 'Unknown', assignee_id: 4 },
			{ assignee: null, assignee_id: undefined },
		];
		expect(groupFilterCql({ query: '', groupBy: 'assignee', label: 'Unknown', rows })).toBe(
			'(assignee IS NULL OR assigneeId IN (4))',
		);
	});

	it('uses an explicit group link when the label is not a row value', () => {
		expect(
			groupFilterCql({
				query: '',
				groupBy: 'linked_items.creator',
				label: 'Ada',
				groupLinks: [{ label: 'Ada', query: 'creator = "Ada"' }],
			}),
		).toBe('creator = "Ada"');
	});

	it('links the whole chart query for an explicit entry without a filter', () => {
		expect(
			groupFilterCql({
				query: 'status_completed = false',
				groupBy: 'linked_items.creator',
				label: 'Ada',
				groupLinks: [{ label: 'Ada' }],
			}),
		).toBe('status_completed = false');
	});

	it('refuses a linked group without an explicit link', () => {
		expect(
			groupFilterCql({ query: '', groupBy: 'linked_items.creator', label: 'Ada' }),
		).toBeNull();
	});

	it('refuses fields whose display value is not a CQL value', () => {
		expect(groupFilterCql({ query: '', groupBy: 'story_points', label: '3' })).toBeNull();
		expect(groupFilterCql({ query: '', groupBy: 'created_at', label: '2026-11-02' })).toBeNull();
		expect(groupFilterCql({ query: '', groupBy: '', label: 'Done' })).toBeNull();
	});
});

describe('groupSearchLinks', () => {
	const buckets = [{ label: 'High' }, { label: 'Low' }, { label: 'Critical' }];

	it('returns one href per bucket, aligned with the input', () => {
		expect(
			groupSearchLinks(buckets, {
				query: 'status_completed = false',
				groupBy: 'priority',
				rows: [{ priority: 'High' }, { priority: 'Low' }, { priority: 'Critical' }],
				searchHref,
			}),
		).toEqual([
			searchHref('(status_completed = false) AND (priority = "High")'),
			searchHref('(status_completed = false) AND (priority = "Low")'),
			searchHref('(status_completed = false) AND (priority = "Critical")'),
		]);
	});

	it('keeps a null for a group the query cannot express', () => {
		expect(
			groupSearchLinks([{ label: 'Ada' }, { label: 'Bob' }], {
				query: '',
				groupBy: 'linked_items.creator',
				groupLinks: [{ label: 'Ada', query: 'creator = "Ada"' }],
				searchHref,
			}),
		).toEqual([searchHref('creator = "Ada"'), null]);
	});

	it('does not link asset charts', () => {
		expect(
			groupSearchLinks(buckets, {
				query: '',
				groupBy: 'status',
				entity: 'asset',
				searchHref,
			}),
		).toEqual([null, null, null]);
	});

	it('does not link without a searchHref callback, as in the builder preview', () => {
		expect(groupSearchLinks(buckets, { query: '', groupBy: 'status' })).toEqual([
			null,
			null,
			null,
		]);
	});
});
