import { fireEvent, render, screen, waitFor } from '@testing-library/svelte';
import { afterEach, beforeEach, describe, expect, test, vi } from 'vitest';

// during outro. Stub it so any sheet transition resolves immediately.
// The page is route-driven: mode ('work' | 'personal') and parent come from
// the /m/new query string. The router mock publishes its store through the
// hoisted holder so tests can point the route at each mode.
const routerMocks = vi.hoisted(() => ({ currentRoute: undefined }));
vi.mock('../router.js', async () => {
  const { writable } = await import('svelte/store');
  routerMocks.currentRoute = writable({
    path: '/m/new',
    view: 'mobile-create',
    params: {},
    query: {},
  });
  return {
    navigate: vi.fn(),
    setNavigationInterceptor: vi.fn(),
    currentRoute: routerMocks.currentRoute,
  };
});

vi.mock('../stores/workspaces.svelte.js', async () => {
  const { readable } = await import('svelte/store');
  const regularWorkspaces = [
    { id: 1, name: 'Acme' },
    { id: 2, name: 'Other' },
  ];
  const workspacesStore = readable({
    regularWorkspaces,
    personalWorkspace: { id: 3, name: 'Personal', is_personal: true },
  });
  workspacesStore.load = async () => regularWorkspaces;
  workspacesStore.searchWorkspaces = vi.fn();
  return { workspacesStore };
});

vi.mock('../stores/workspacePermissions.svelte.js', () => ({
  workspacePermissions: { canCreate: (id) => id !== 2 },
}));

// Sub-item context loads through the same summary endpoint the item detail
// uses (workspace + allowed sub-issue types).
vi.mock('./mobileItemDetailData.js', () => ({
  loadMobileItemDetailSummary: vi.fn(),
}));

// api — spy on items.create so we can assert the parent_id payload.
vi.mock('../api/items.js', () => ({
  items: { create: vi.fn() },
}));

vi.mock('../api/configuration.js', () => ({
  itemTypes: { getAll: vi.fn() },
  itemTemplates: { getAll: vi.fn().mockResolvedValue([]) },
  customFields: { getAll: vi.fn().mockResolvedValue([]) },
  screens: { getFields: vi.fn().mockResolvedValue([]) },
}));

vi.mock('../api/planning.js', () => ({
  milestones: { getAll: vi.fn().mockResolvedValue([]) },
  iterations: { getAll: vi.fn().mockResolvedValue([]) },
  milestoneCategories: { getAll: vi.fn().mockResolvedValue([]) },
}));

vi.mock('../api/time.js', () => ({
  time: { projects: { getByWorkspace: vi.fn().mockResolvedValue([]) } },
}));

vi.mock('../api/teams.js', () => ({
  teams: { getAll: vi.fn().mockResolvedValue([{ id: 21, name: 'Platform' }]) },
}));

vi.mock('../api/workspaces.js', () => ({
  workspaces: {
    get: vi.fn().mockResolvedValue({}),
    getPriorities: vi.fn().mockResolvedValue([]),
    getEffectiveConfig: vi.fn().mockResolvedValue({ screens: { create: 55 } }),
  },
}));

vi.mock('../api/users.js', () => ({
  getAssignableUsers: vi.fn().mockResolvedValue([]),
}));

vi.mock('../api/misc.js', () => ({
  labels: {
    getAll: vi.fn().mockResolvedValue([]),
    create: vi.fn(),
  },
}));

import { customFields, itemTemplates, itemTypes, screens } from '../api/configuration.js';
import { items } from '../api/items.js';
import { labels } from '../api/misc.js';
import { iterations, milestones } from '../api/planning.js';
import { time } from '../api/time.js';
import { getAssignableUsers } from '../api/users.js';
import { workspaces } from '../api/workspaces.js';
import GlobalConfirmDialog from '../dialogs/GlobalConfirmDialog.svelte';
import { navigate, setNavigationInterceptor } from '../router.js';
import { i18n } from '../stores/i18n.svelte.js';
import { workspacesStore } from '../stores/workspaces.svelte.js';
import MobileCreatePage from './MobileCreatePage.svelte';
import { loadMobileItemDetailSummary } from './mobileItemDetailData.js';

const PARENT = { id: 777, title: 'Epic: Mobile parity', workspace_id: 1 };
const SUB_TYPES = [
  { id: 10, name: 'Story', hierarchy_level: 1 },
  { id: 11, name: 'Task', hierarchy_level: 1 },
];

function setRoute(query) {
  routerMocks.currentRoute.set({
    path: '/m/new',
    view: 'mobile-create',
    params: {},
    query,
  });
}

afterEach(() => {
  document.body.innerHTML = '';
  sessionStorage.clear();
  localStorage.clear();
  vi.clearAllMocks();
  vi.mocked(loadMobileItemDetailSummary).mockReset();
});

beforeEach(async () => {
  // PR #284 migrated the create page onto the i18n runtime; load the real
  // English catalog so t() keys resolve to the copy these tests assert on.
  await i18n.setLocale('en');
  items.create.mockReset();
  itemTypes.getAll.mockReset();
  itemTemplates.getAll.mockReset().mockResolvedValue([]);
  customFields.getAll.mockReset().mockResolvedValue([]);
  screens.getFields.mockReset().mockResolvedValue([]);
  milestones.getAll.mockReset().mockResolvedValue([]);
  iterations.getAll.mockReset().mockResolvedValue([]);
  time.projects.getByWorkspace.mockReset().mockResolvedValue([]);
  workspaces.getPriorities.mockReset().mockResolvedValue([]);
  workspaces.get.mockReset().mockResolvedValue({});
  workspaces.getEffectiveConfig.mockReset().mockResolvedValue({ screens: { create: 55 } });
  getAssignableUsers.mockReset().mockResolvedValue([]);
  labels.getAll.mockReset().mockResolvedValue([]);
  labels.create.mockReset();
});

test('offers only configured top-level types and selects the new workspace default on switch', async () => {
  workspacesStore.searchWorkspaces.mockResolvedValueOnce({
    workspaces: [{ id: 452, name: 'Remote team' }],
  });
  itemTypes.getAll.mockResolvedValue([
    { id: 1, name: 'Initiative', hierarchy_level: 0 },
    { id: 4, name: 'Task', hierarchy_level: 2 },
    { id: 5, name: 'Bug', hierarchy_level: 2, sort_order: 1 },
    { id: 6, name: 'Sub-task', hierarchy_level: -1 },
  ]);
  workspaces.getEffectiveConfig.mockImplementation(async (id) =>
    id === 1
      ? { item_type_ids: [4], default_item_type_id: 4 }
      : { item_type_ids: [4, 5, 6], default_item_type_id: 5 }
  );
  items.create.mockResolvedValue({ id: 999 });
  setRoute({});
  render(MobileCreatePage);
  const picker = screen.getByTestId('create-type');
  const options = () => Array.from(picker.options, (option) => option.textContent);
  await waitFor(() => expect(options()).toEqual(['Task']));
  expect(picker).toHaveValue('4');
  expect(itemTemplates.getAll.mock.calls.map(([id, params]) => [id, params.item_type_id])).toEqual([
    [1, 4],
  ]);

  await fireEvent.click(screen.getByTestId('create-workspace'));
  await fireEvent.input(screen.getByTestId('create-workspace-search'), {
    target: { value: 'Remote' },
  });
  await fireEvent.click(await screen.findByTestId('create-workspace-option-452'));
  await waitFor(() => expect(options()).toEqual(['Task', 'Bug']));
  expect(picker).toHaveValue('5');
  expect(itemTemplates.getAll.mock.calls.map(([id, params]) => [id, params.item_type_id])).toEqual([
    [1, 4],
    [452, 5],
  ]);
  await fireEvent.input(screen.getByTestId('create-title'), { target: { value: 'Switched' } });
  const save = screen.getByTestId('editor-save');
  await waitFor(() => expect(save).toBeEnabled());
  await fireEvent.click(save);
  await waitFor(() =>
    expect(items.create).toHaveBeenCalledWith(
      expect.objectContaining({ workspace_id: 452, item_type_id: 5 })
    )
  );
});

test('restores an explicit choice only while the workspace still allows it', async () => {
  itemTypes.getAll.mockResolvedValue([
    { id: 4, name: 'Task' },
    { id: 5, name: 'Bug' },
  ]);
  workspaces.getEffectiveConfig.mockResolvedValue({
    item_type_ids: [4, 5],
    default_item_type_id: 4,
  });
  setRoute({});
  const first = render(MobileCreatePage);
  const picker = screen.getByTestId('create-type');
  await waitFor(() => expect(picker).toHaveValue('4'));
  await fireEvent.change(picker, { target: { value: '5' } });
  first.unmount();

  const second = render(MobileCreatePage);
  await waitFor(() => expect(screen.getByTestId('create-type')).toHaveValue('5'));
  second.unmount();

  workspaces.getEffectiveConfig.mockResolvedValue({ item_type_ids: [4], default_item_type_id: 4 });
  render(MobileCreatePage);
  await waitFor(() => expect(screen.getByTestId('create-type')).toHaveValue('4'));
});

test('keeps the global catalog out of the picker while configuration is pending or fails', async () => {
  const config = Promise.withResolvers();
  itemTypes.getAll.mockResolvedValue([{ id: 1, name: 'Initiative' }]);
  workspaces.getEffectiveConfig.mockReturnValue(config.promise);
  setRoute({});
  render(MobileCreatePage);
  await fireEvent.input(screen.getByTestId('create-title'), { target: { value: 'Waiting' } });
  const type = screen.getByTestId('create-type');
  expect(type).toBeDisabled();
  expect(type.options).toHaveLength(0);
  expect(screen.getByTestId('editor-save')).toBeDisabled();
  config.resolve(null);
  expect(await screen.findByTestId('editor-error')).toHaveTextContent('Failed to load item types');
  expect(type.options).toHaveLength(0);
  expect(screen.getByTestId('editor-save')).toBeDisabled();
  expect(itemTemplates.getAll).not.toHaveBeenCalled();
});

test('searches outside the cached directory and creates in the selected permitted workspace', async () => {
  workspacesStore.searchWorkspaces.mockResolvedValueOnce({
    workspaces: [
      { id: 2, name: 'Other' },
      { id: 3, name: 'Personal', is_personal: true },
      { id: 452, name: 'Remote team' },
    ],
  });
  itemTypes.getAll.mockResolvedValue([{ id: 10, name: 'Story' }]);
  items.create.mockResolvedValue({ id: 999 });
  setRoute({});
  render(MobileCreatePage);
  const picker = screen.getByTestId('create-workspace');
  await fireEvent.click(picker);
  expect(screen.queryByTestId('create-workspace-option-2')).not.toBeInTheDocument();
  await fireEvent.input(screen.getByTestId('create-workspace-search'), {
    target: { value: 'Remote' },
  });
  const match = await screen.findByTestId('create-workspace-option-452');
  expect(screen.queryByTestId('create-workspace-option-2')).not.toBeInTheDocument();
  expect(screen.queryByTestId('create-workspace-option-3')).not.toBeInTheDocument();
  await fireEvent.click(match);
  expect(picker).toHaveTextContent('Remote team');
  await fireEvent.input(screen.getByTestId('create-title'), { target: { value: 'New item' } });
  await fireEvent.click(screen.getByTestId('editor-save'));
  await waitFor(() =>
    expect(items.create).toHaveBeenCalledWith(
      expect.objectContaining({ title: 'New item', workspace_id: 452 })
    )
  );
});

describe('MobileCreatePage — child creation', () => {
  test('renders child context and locks type picker to the allowed sub-issue types', async () => {
    vi.mocked(loadMobileItemDetailSummary).mockResolvedValue({
      item: PARENT,
      available_sub_issue_types: SUB_TYPES,
    });
    setRoute({ parent: '777' });
    render(MobileCreatePage);

    expect(await screen.findByTestId('create-parent')).toHaveTextContent('Epic: Mobile parity');
    expect(screen.getByTestId('editor-title')).toHaveTextContent('New sub-item');

    const typeSelect = await screen.findByTestId('create-type');
    await waitFor(() => {
      const options = [...typeSelect.options].map((o) => o.textContent);
      expect(options).toEqual(['Story', 'Task']);
    });

    // Workspace is locked to the parent's workspace (disabled, Acme selected).
    const picker = screen.getByTestId('create-workspace');
    expect(picker).toHaveAttribute('aria-disabled', 'true');
    expect(picker).toHaveTextContent('Acme');
    await fireEvent.click(picker);
    expect(screen.queryByTestId('create-workspace-search')).not.toBeInTheDocument();
    // The parent summary is the only context load — item types are not fetched.
    expect(itemTypes.getAll).not.toHaveBeenCalled();
  });

  test('submit creates the item under the parent with parent_id set and returns to the parent', async () => {
    vi.mocked(loadMobileItemDetailSummary).mockResolvedValue({
      item: PARENT,
      available_sub_issue_types: SUB_TYPES,
    });
    items.create.mockResolvedValue({ id: 999, title: 'New sub' });
    setRoute({ parent: '777' });
    render(MobileCreatePage);

    await fireEvent.input(await screen.findByTestId('create-title'), {
      target: { value: 'New sub' },
    });

    await fireEvent.click(screen.getByTestId('editor-save'));

    await waitFor(() => {
      expect(items.create).toHaveBeenCalledTimes(1);
    });
    expect(items.create).toHaveBeenCalledWith(
      expect.objectContaining({
        title: 'New sub',
        workspace_id: 1,
        item_type_id: 10, // first allowed sub-issue type
        parent_id: 777,
        label_ids: [],
      })
    );
    expect(navigate).toHaveBeenCalledWith('/m/items/777', { replace: true });
  });
});

describe('MobileCreatePage — configured fields (WI-553)', () => {
  test('renders required configured fields and submits their values', async () => {
    items.create.mockResolvedValue({ id: 999, title: 'Screened item' });
    itemTypes.getAll.mockResolvedValue([{ id: 10, name: 'Story' }]);
    customFields.getAll.mockResolvedValue([{ id: 7, name: 'Risk', field_type: 'text' }]);
    screens.getFields.mockResolvedValue([
      { id: 1, field_type: 'system', field_identifier: 'story_points', is_required: true },
      { id: 2, field_type: 'custom', field_identifier: '7', is_required: true },
    ]);

    setRoute({});
    render(MobileCreatePage);

    await fireEvent.input(await screen.findByTestId('create-title'), {
      target: { value: 'Screened item' },
    });

    const storyPoints = await screen.findByTestId('configured-system-story_points');
    await fireEvent.input(storyPoints.querySelector('input'), { target: { value: '3' } });

    const risk = await screen.findByTestId('configured-custom-7');
    await fireEvent.input(risk.querySelector('input'), { target: { value: 'High' } });

    await fireEvent.click(screen.getByTestId('editor-save'));

    await waitFor(() => expect(items.create).toHaveBeenCalledTimes(1));
    expect(items.create).toHaveBeenCalledWith(
      expect.objectContaining({
        title: 'Screened item',
        workspace_id: 1,
        item_type_id: 10,
        story_points: 3,
        custom_field_values: { 7: 'High' },
      })
    );
  });

  test('ignores a required linking field that create cannot satisfy', async () => {
    items.create.mockResolvedValue({ id: 999, title: 'No link needed' });
    itemTypes.getAll.mockResolvedValue([{ id: 10, name: 'Story' }]);
    customFields.getAll.mockResolvedValue([{ id: 9, name: 'Blocks', field_type: 'linking' }]);
    screens.getFields.mockResolvedValue([
      { id: 2, field_type: 'custom', field_identifier: '9', is_required: true },
    ]);

    setRoute({});
    render(MobileCreatePage);

    await fireEvent.input(await screen.findByTestId('create-title'), {
      target: { value: 'No link needed' },
    });

    await waitFor(() => expect(screen.getByTestId('editor-save')).toBeEnabled());
    await fireEvent.click(screen.getByTestId('editor-save'));

    await waitFor(() => expect(items.create).toHaveBeenCalledTimes(1));
    expect(items.create).toHaveBeenCalledWith(
      expect.objectContaining({
        title: 'No link needed',
        custom_field_values: {},
      })
    );
    expect(screen.queryByTestId('configured-custom-9')).not.toBeInTheDocument();
  });
});

describe('MobileCreatePage — sheet-based property pickers', () => {
  beforeEach(() => {
    workspaces.get.mockResolvedValue({});
    workspaces.getPriorities.mockResolvedValue([
      { id: 5, name: 'High', color: '#ef4444', sort_order: 1 },
      { id: 6, name: 'Low', color: '#94a3b8', sort_order: 2 },
    ]);
    labels.getAll.mockResolvedValue([
      { id: 31, name: 'bug' },
      { id: 32, name: 'ux' },
    ]);
    milestones.getAll.mockResolvedValue([
      { id: 41, name: 'Sprint 9' },
      { id: 42, name: 'Sprint 10' },
    ]);
  });

  function mockScreenWith(fields) {
    items.create.mockResolvedValue({ id: 999 });
    itemTypes.getAll.mockResolvedValue([{ id: 10, name: 'Story' }]);
    customFields.getAll.mockResolvedValue([]);
    screens.getFields.mockResolvedValue(fields);
  }

  test('validates a required team and submits the selection', async () => {
    mockScreenWith([{ field_type: 'system', field_identifier: 'team', is_required: true }]);
    setRoute({});
    render(MobileCreatePage);
    await fireEvent.input(screen.getByTestId('create-title'), { target: { value: 'Team item' } });
    const team = await screen.findByTestId('create-field-team');
    const save = screen.getByTestId('editor-save');
    await waitFor(() => expect(save).toBeEnabled());
    await fireEvent.click(save);
    expect(await screen.findByText('Team is required')).toBeInTheDocument();
    expect(items.create).not.toHaveBeenCalled();
    await fireEvent.change(team, { target: { value: '21' } });
    await fireEvent.click(save);
    await waitFor(() =>
      expect(items.create).toHaveBeenCalledWith(expect.objectContaining({ team_id: 21 }))
    );
  });

  test('priority edits through a sheet and lands in the payload', async () => {
    mockScreenWith([
      { id: 1, field_type: 'system', field_identifier: 'priority', is_required: true },
    ]);
    setRoute({});
    render(MobileCreatePage);
    await fireEvent.input(await screen.findByTestId('create-title'), {
      target: { value: 'Prioritized' },
    });
    await fireEvent.click(await screen.findByTestId('create-field-priority'));
    const sheet = await screen.findByTestId('priority-sheet');
    expect(sheet).toBeInTheDocument();
    await fireEvent.click(screen.getByTestId('mobile-sheet-option-5'));
    await waitFor(() => expect(sheet).not.toBeInTheDocument());
    expect(screen.getByTestId('create-field-priority')).toHaveTextContent('High');

    await fireEvent.click(screen.getByTestId('editor-save'));
    await waitFor(() => expect(items.create).toHaveBeenCalledTimes(1));
    expect(items.create).toHaveBeenCalledWith(expect.objectContaining({ priority_id: 5 }));
  });

  test('milestone and labels are multi-select sheets and land in the payload', async () => {
    mockScreenWith([
      { id: 1, field_type: 'system', field_identifier: 'milestone', is_required: true },
      { id: 2, field_type: 'system', field_identifier: 'labels', is_required: true },
    ]);
    setRoute({});
    render(MobileCreatePage);

    await fireEvent.input(await screen.findByTestId('create-title'), {
      target: { value: 'Tagged' },
    });

    // Toggle two milestones; the sheet stays open until Done.
    await fireEvent.click(await screen.findByTestId('create-field-milestone'));
    await screen.findByTestId('milestone-sheet');
    await fireEvent.click(screen.getByTestId('mobile-sheet-option-41'));
    await fireEvent.click(screen.getByTestId('mobile-sheet-option-42'));
    expect(screen.getByTestId('mobile-sheet-option-41')).toHaveAttribute('aria-selected', 'true');
    await fireEvent.click(screen.getByTestId('mobile-sheet-done'));
    await waitFor(() =>
      expect(screen.getByTestId('create-field-milestone')).toHaveTextContent('Sprint 9, Sprint 10')
    );

    // Toggle one label on and back off, then keep the other.
    await fireEvent.click(screen.getByTestId('create-field-labels'));
    await screen.findByTestId('labels-sheet');
    await fireEvent.click(screen.getByTestId('mobile-sheet-option-31'));
    await fireEvent.click(screen.getByTestId('mobile-sheet-option-31'));
    await fireEvent.click(screen.getByTestId('mobile-sheet-option-32'));
    await fireEvent.click(screen.getByTestId('mobile-sheet-done'));

    await fireEvent.click(screen.getByTestId('editor-save'));
    await waitFor(() => expect(items.create).toHaveBeenCalledTimes(1));
    expect(items.create).toHaveBeenCalledWith(
      expect.objectContaining({
        milestone_ids: [41, 42],
        label_ids: [32],
      })
    );
  });
});

describe('MobileCreatePage — draft persistence', () => {
  test('title survives a remount via sessionStorage and clears after create', async () => {
    items.create.mockResolvedValue({ id: 999, title: 'Drafted' });
    itemTypes.getAll.mockResolvedValue([{ id: 10, name: 'Story' }]);

    setRoute({});
    const { unmount } = render(MobileCreatePage);
    await fireEvent.input(await screen.findByTestId('create-title'), {
      target: { value: 'Drafted' },
    });
    expect(sessionStorage.getItem('ws-draft:m-create:work')).toContain('Drafted');
    unmount();

    // A fresh mount (as after a reload) restores the draft.
    setRoute({});
    render(MobileCreatePage);
    expect(await screen.findByTestId('create-title')).toHaveValue('Drafted');

    await waitFor(() => expect(screen.getByTestId('editor-save')).toBeEnabled());
    await fireEvent.click(screen.getByTestId('editor-save'));
    await waitFor(() => expect(items.create).toHaveBeenCalledTimes(1));
    expect(sessionStorage.getItem('ws-draft:m-create:work')).toBeNull();
  });
});

describe('MobileCreatePage — back-gesture guard', () => {
  beforeEach(() => {
    itemTypes.getAll.mockResolvedValue([{ id: 10, name: 'Story' }]);
  });

  test('registers the navigation interceptor while mounted and clears it on unmount', async () => {
    setRoute({});
    const { unmount } = render(MobileCreatePage);
    await screen.findByTestId('create-title');

    expect(setNavigationInterceptor).toHaveBeenCalledTimes(1);
    expect(typeof setNavigationInterceptor.mock.calls[0][0]).toBe('function');

    unmount();
    expect(setNavigationInterceptor).toHaveBeenLastCalledWith(null);
  });

  test('the interceptor lets clean navigation through and vetoes with a confirm sheet when dirty', async () => {
    setRoute({});
    render(MobileCreatePage);
    await screen.findByTestId('create-title');

    const intercept = setNavigationInterceptor.mock.calls[0][0];
    expect(intercept()).toBe(false);
    expect(screen.queryByTestId('create-discard-sheet')).not.toBeInTheDocument();

    await fireEvent.input(screen.getByTestId('create-title'), {
      target: { value: 'Draft' },
    });
    expect(intercept()).toBe(true);
    expect(await screen.findByTestId('create-discard-sheet')).toBeInTheDocument();
  });
});

describe('MobileCreatePage — work item templates (WI-538)', () => {
  test('keeps the draft and picker selection until template replacement is confirmed', async () => {
    itemTypes.getAll.mockResolvedValue([{ id: 10, name: 'Task' }]);
    itemTemplates.getAll.mockResolvedValue([
      { id: 60, name: 'Standup', mode: 'selectable', description_body: 'Yesterday' },
      { id: 61, name: 'Retro', mode: 'selectable', description_body: 'Highlights' },
    ]);
    setRoute({});
    render(GlobalConfirmDialog);
    render(MobileCreatePage);
    const picker = await screen.findByTestId('template-picker');
    const description = screen.getByTestId('create-description');
    const choose = (value) => fireEvent.change(picker, { target: { value } });
    await choose('60');
    await choose('61');
    expect(description).toHaveValue('Highlights');
    expect(screen.queryByTestId('dialog-modal')).not.toBeInTheDocument();

    await fireEvent.input(description, { target: { value: 'My edited notes' } });
    await choose('60');
    expect(description).toHaveValue('My edited notes');
    await fireEvent.click(await screen.findByTestId('dialog-cancel'));
    expect(description).toHaveValue('My edited notes');
    expect(picker).toHaveValue('61');

    await choose('60');
    await fireEvent.click(await screen.findByTestId('dialog-confirm'));
    expect(description).toHaveValue('Yesterday');
    expect(picker).toHaveValue('60');
  });

  test('locks the mandatory template choice but lets the author complete the description', async () => {
    itemTypes.getAll.mockResolvedValue([{ id: 10, name: 'Bug' }]);
    itemTemplates.getAll.mockResolvedValue([
      { id: 50, name: 'Bug report', mode: 'mandatory', description_body: '## Repro' },
    ]);

    setRoute({});
    render(MobileCreatePage);

    const description = await screen.findByTestId('create-description');
    await waitFor(() => expect(description).toHaveValue('## Repro'));

    // Mandatory lock chip shown; no selectable picker.
    expect(await screen.findByTestId('template-picker-locked')).toHaveTextContent(
      'Bug report (enforced)'
    );
    expect(screen.queryByTestId('template-picker')).not.toBeInTheDocument();
    expect(description).not.toHaveAttribute('readonly');
    await fireEvent.input(description, { target: { value: '## Repro\nOpen the picker' } });
    await fireEvent.input(screen.getByTestId('create-title'), { target: { value: 'Bug' } });
    items.create.mockResolvedValue({ id: 999 });
    await fireEvent.click(screen.getByTestId('editor-save'));
    await waitFor(() =>
      expect(items.create).toHaveBeenCalledWith(
        expect.objectContaining({ description: '## Repro\nOpen the picker' })
      )
    );
  });

  test('offers selectable templates in a picker and applies the chosen body', async () => {
    itemTypes.getAll.mockResolvedValue([{ id: 10, name: 'Task' }]);
    itemTemplates.getAll.mockResolvedValue([
      { id: 60, name: 'Standup', mode: 'selectable', description_body: '- did' },
      { id: 61, name: 'Retro', mode: 'selectable', description_body: '- went' },
    ]);

    setRoute({});
    render(MobileCreatePage);

    const picker = await screen.findByTestId('template-picker');
    await waitFor(() => {
      const options = [...picker.options].map((o) => o.textContent);
      expect(options).toEqual(['No template', 'Standup', 'Retro']);
    });

    await fireEvent.change(picker, { target: { value: '61' } });
    expect(screen.getByTestId('create-description')).toHaveValue('- went');
  });

  test('skips template loading in personal mode and navigates back to Personal on save', async () => {
    items.create.mockResolvedValue({ id: 999, title: 'Chore' });

    setRoute({ mode: 'personal' });
    render(MobileCreatePage);

    // Personal tasks are title-only — no type, no description, no template UI.
    await screen.findByTestId('create-title');
    expect(screen.queryByTestId('template-picker')).not.toBeInTheDocument();
    expect(screen.queryByTestId('template-picker-locked')).not.toBeInTheDocument();
    expect(itemTemplates.getAll).not.toHaveBeenCalled();

    await fireEvent.input(screen.getByTestId('create-title'), {
      target: { value: 'Chore' },
    });

    await fireEvent.click(screen.getByTestId('editor-save'));

    await waitFor(() => expect(items.create).toHaveBeenCalledTimes(1));
    expect(items.create).toHaveBeenCalledWith(
      expect.objectContaining({ title: 'Chore', workspace_id: 3 })
    );
    expect(navigate).toHaveBeenCalledWith('/m/personal', { replace: true });
  });
});
