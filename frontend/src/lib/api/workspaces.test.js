import { beforeEach, describe, expect, it, vi } from 'vitest';

vi.mock('./core.js', () => ({
  fetchAllV2Pages: vi.fn(),
  fetchAPI: vi.fn(),
  fetchV2Data: vi.fn(),
}));

vi.mock('./createCrudClient.js', () => ({
  createCrudClient: vi.fn(() => ({})),
}));

const { fetchAPI, fetchV2Data } = await import('./core.js');
const { workspaces } = await import('./workspaces.js');

describe('workspace API', () => {
  it('fetches date-bounded chart counts through v2 with the caller signal', async () => {
    const controller = new AbortController();
    const document = { buckets: [{ date: '2030-01-09', created: 1007 }] };
    fetchV2Data.mockResolvedValueOnce(document);
    await expect(
      workspaces.getOverviewCharts(
        42,
        {
          from: '2030-01-03',
          to: '2030-01-09',
          collection_id: 9,
          series: 'created,completed',
        },
        { signal: controller.signal }
      )
    ).resolves.toBe(document);
    expect(fetchV2Data).toHaveBeenCalledExactlyOnceWith(
      '/workspaces/42/overview-charts?from=2030-01-03&to=2030-01-09&collection_id=9&series=created%2Ccompleted',
      { signal: controller.signal }
    );
  });

  beforeEach(() => {
    fetchAPI.mockReset();
    fetchV2Data.mockReset();
  });

  it('loads the workspace reference graph through one bootstrap request', async () => {
    fetchAPI.mockResolvedValue({ workspace: { id: 42 } });

    await workspaces.getBootstrap(42);

    expect(fetchAPI).toHaveBeenCalledOnce();
    expect(fetchAPI).toHaveBeenCalledWith('/workspaces/42/bootstrap', expect.any(Object));
  });

  it('orders bootstrap iterations without changing the cached workspace response', async () => {
    const later = { id: 1, status: 'planned', start_date: '2027-03-01' };
    const sooner = { id: 2, status: 'planned', start_date: '2027-01-01' };
    const active = { id: 3, status: 'active', start_date: '2026-12-01' };
    const bootstrap = { workspace: { id: 42 }, iterations: [later, sooner, active] };
    fetchAPI.mockResolvedValue(bootstrap);
    await expect(workspaces.getBootstrap(42)).resolves.toEqual({
      ...bootstrap, iterations: [active, sooner, later],
    });
    expect(bootstrap.iterations).toEqual([later, sooner, active]);
  });

  it('loads workspace-visible time projects from the canonical v2 owner path', async () => {
    fetchV2Data.mockResolvedValue([]);

    await workspaces.getProjects(42);

    expect(fetchV2Data).toHaveBeenCalledOnce();
    expect(fetchV2Data).toHaveBeenCalledWith('/workspaces/42/time-projects', {});
  });

  it('normalizes workspace-scoped v2 statuses', async () => {
    fetchV2Data.mockResolvedValue([
      {
        id: 3,
        category: {
          id: 30,
          name: 'Done',
          builtin_key: 'done',
          color: '#22c55e',
          is_completed: true,
        },
      },
    ]);

    await expect(workspaces.getStatuses(42)).resolves.toEqual([
      expect.objectContaining({
        category_id: 30,
        category_name: 'Done',
        category_builtin_key: 'done',
        category_color: '#22c55e',
        is_completed: true,
      }),
    ]);
  });
});
