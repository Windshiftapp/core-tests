import { describe, expect, it } from 'vitest';
import { boardCreateScope } from './boardCreateScope.js';

const workspace = { id: 7, key: 'PROD', name: 'Product' };
const task = { id: 2, name: 'Task' };
const bug = { id: 3, name: 'Bug' };
const statuses = [{ id: 1, name: 'Open' }, { id: 2, name: 'Review' }];

describe('board creation destinations', () => {
  it('combines collection and view restrictions with the selected workflow', () => {
    const resolve = boardCreateScope(
      'workspace IN ("Product", ENG) AND itemType IN (2, Bug)',
      'NOT (type = Bug) AND status_id != 1',
      statuses
    );
    expect(resolve([1, 2], workspace, task)).toEqual({ statusId: 2, verified: true });
    expect(resolve([1, 2], workspace, bug)).toBeNull();
    expect(resolve([1, 2], workspace, task, [statuses[0]])).toBeNull();
    expect(resolve([1, 2], { id: 9, name: 'Other', key: 'OTHER' }, task)).toBeNull();
  });

  it('does not lose a restriction or promise placement for a server-only predicate', () => {
    const resolve = boardCreateScope(
      'workspaceKey = PROD AND (type = Bug OR assignee = currentUser())',
      'item_type_id NOT IN (4, 5)',
      statuses
    );
    expect(resolve([1], workspace, task)?.verified).toBe(false);
    expect(resolve([1], workspace, bug)?.verified).toBe(true);
    expect(resolve([1], workspace, { id: 5, name: 'Story' })).toBeNull();
    expect(resolve([1], { ...workspace, key: 'QA' }, task)).toBeNull();
  });

  it('keeps a known sub-filter when the saved query cannot be parsed locally', () => {
    const resolve = boardCreateScope('unsupported ???', 'status = Review', statuses);
    expect(resolve([1], workspace, task)).toBeNull();
    expect(resolve([2], workspace, task)?.verified).toBe(false);
  });
});
