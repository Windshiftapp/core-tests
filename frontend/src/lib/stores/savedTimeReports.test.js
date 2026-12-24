import { beforeEach, describe, expect, it, vi } from 'vitest';

const mocks = vi.hoisted(() => ({
  getAll: vi.fn(),
  create: vi.fn(),
  delete: vi.fn(),
}));

vi.mock('../api/time.js', () => ({
  time: {
    savedReports: {
      getAll: mocks.getAll,
      create: mocks.create,
      delete: mocks.delete,
    },
  },
}));

vi.mock('./auth.svelte.js', () => ({
  authStore: { currentUser: { id: 1 } },
}));

const { savedTimeReports } = await import('./savedTimeReports.svelte.js');

function report(id, name) {
  return {
    id,
    name,
    mode: 'personal',
    customer_id: null,
    customer_name: '',
    project_id: null,
    project_name: '',
    date_from: '2026-01-01',
    date_to: '2026-01-31',
    description_filter: '',
    created_at: 1_767_225_600,
    updated_at: 1_767_225_600,
  };
}

beforeEach(() => {
  vi.clearAllMocks();
  savedTimeReports.reset();
});

describe('saved time reports store', () => {
  it('keeps a newly created report when an earlier list request resolves later', async () => {
    let resolveList;
    mocks.getAll.mockReturnValue(
      new Promise((resolve) => {
        resolveList = resolve;
      })
    );
    const created = report(2, 'New report');
    mocks.create.mockResolvedValue(created);

    const loading = savedTimeReports.ensureLoaded();
    const saving = savedTimeReports.create({ ...created, name: created.name });

    resolveList([report(1, 'Existing report')]);
    await loading;
    await saving;

    expect(savedTimeReports.reports.map((entry) => entry.name)).toEqual([
      'New report',
      'Existing report',
    ]);
  });
});
