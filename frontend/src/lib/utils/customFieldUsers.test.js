import { describe, expect, test } from 'vitest';
import {
	customFieldUserName,
	customFieldUserEntries,
	resolveCustomFieldUsers,
} from './customFieldUsers.js';

const users = [
	{ id: 1, first_name: 'Black', last_name: 'Jack', username: 'blackjack' },
	{ id: 2, first_name: 'Bob', last_name: 'Smith', username: 'bob' },
];

describe('customFieldUserEntries', () => {
	test('accepts a single value and an array of mixed id and object entries', () => {
		expect(customFieldUserEntries(1)).toEqual([{ id: 1, name: '' }]);
		expect(customFieldUserEntries(['2', { id: 3, name: 'Cara Jones' }])).toEqual([
			{ id: 2, name: '' },
			{ id: 3, name: 'Cara Jones' },
		]);
	});

	test('drops blank entries', () => {
		expect(customFieldUserEntries(null)).toEqual([]);
		expect(customFieldUserEntries('')).toEqual([]);
		expect(customFieldUserEntries(['', null, {}])).toEqual([]);
	});
});

describe('resolveCustomFieldUsers', () => {
	test('resolves ids against the user catalog', () => {
		expect(resolveCustomFieldUsers([1, '2'], users)).toEqual(users);
	});

	test('keeps a stored name when the catalog lacks the account', () => {
		expect(resolveCustomFieldUsers([99, { id: 98, name: 'Off Board' }, { name: 'No Id' }], users)).toEqual([
			{ id: 99 },
			{ id: 98, name: 'Off Board' },
			{ id: null, name: 'No Id' },
		]);
	});
});

describe('customFieldUserName', () => {
	test('prefers the full name and falls back to username or stored name', () => {
		expect(customFieldUserName(users[0])).toBe('Black Jack');
		expect(customFieldUserName({ username: 'bob' })).toBe('bob');
		expect(customFieldUserName({ name: 'Stored Name' })).toBe('Stored Name');
		expect(customFieldUserName(null)).toBe('');
	});
});
