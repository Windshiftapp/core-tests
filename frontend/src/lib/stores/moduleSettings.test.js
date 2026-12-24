import { get } from 'svelte/store';
import { beforeEach, describe, expect, it, vi } from 'vitest';

const mocks = vi.hoisted(() => ({
  getModuleSettings: vi.fn(),
  updateModuleSettings: vi.fn(),
}));

vi.mock('../api/admin.js', () => ({
  setup: {
    getModuleSettings: mocks.getModuleSettings,
    updateModuleSettings: mocks.updateModuleSettings,
  },
}));

const { moduleSettings } = await import('./moduleSettings.js');

const hydrated = {
  time_tracking_enabled: true,
  test_management_enabled: true,
  workspace_managed_agents: true,
};

describe('moduleSettings.ensureLoaded', () => {
  beforeEach(() => {
    vi.clearAllMocks();
    mocks.getModuleSettings.mockResolvedValue(hydrated);
  });

  it('skips the request when the shell already hydrated the snapshot', async () => {
    moduleSettings.hydrate(hydrated);

    await moduleSettings.ensureLoaded();

    expect(mocks.getModuleSettings).not.toHaveBeenCalled();
    expect(get(moduleSettings).loaded).toBe(true);
  });

  it('shares one in-flight request between concurrent callers', async () => {
    const first = moduleSettings.reload();
    const second = moduleSettings.ensureLoaded();

    await Promise.all([first, second]);

    expect(mocks.getModuleSettings).toHaveBeenCalledTimes(1);
  });

  it('keeps a failed fetch retryable instead of serving defaults as loaded', async () => {
    const errorSpy = vi.spyOn(console, 'error').mockImplementation(() => {});
    mocks.getModuleSettings.mockRejectedValueOnce(new Error('offline'));

    await moduleSettings.reload();
    expect(get(moduleSettings).loaded).toBe(false);

    await moduleSettings.ensureLoaded();
    errorSpy.mockRestore();

    expect(mocks.getModuleSettings).toHaveBeenCalledTimes(2);
    expect(get(moduleSettings).loaded).toBe(true);
  });

  it('does not let an older GET overwrite a forced reload', async () => {
    let resolveOld;
    mocks.getModuleSettings.mockImplementationOnce(
      () =>
        new Promise((resolve) => {
          resolveOld = resolve;
        })
    );
    const oldReload = moduleSettings.reload();

    mocks.getModuleSettings.mockResolvedValueOnce({ ...hydrated, workspace_managed_agents: false });
    await moduleSettings.reload();

    resolveOld({ ...hydrated, workspace_managed_agents: true });
    await oldReload;

    expect(get(moduleSettings).workspace_managed_agents).toBe(false);
  });

  it('lets shell hydration supersede a pending GET', async () => {
    let resolveOld;
    mocks.getModuleSettings.mockImplementationOnce(
      () =>
        new Promise((resolve) => {
          resolveOld = resolve;
        })
    );
    const pending = moduleSettings.reload();

    moduleSettings.hydrate({ ...hydrated, workspace_managed_agents: false });
    resolveOld({ ...hydrated, workspace_managed_agents: true });
    await pending;

    expect(get(moduleSettings).workspace_managed_agents).toBe(false);
  });
});
