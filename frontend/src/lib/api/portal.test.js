import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

describe('portal bootstrap API', () => {
  let fetchSpy;

  beforeEach(() => {
    fetchSpy = vi.fn().mockResolvedValue(
      new Response(JSON.stringify({}), {
        status: 200,
        headers: { 'Content-Type': 'application/json' },
      })
    );
    vi.stubGlobal('fetch', fetchSpy);
  });

  afterEach(() => {
    vi.unstubAllGlobals();
    vi.restoreAllMocks();
  });

  it('loads the public portal shell with one aggregate request', async () => {
    const { portal } = await import('./portal.js');

    await portal.getBootstrap('support');

    expect(fetchSpy).toHaveBeenCalledOnce();
    expect(fetchSpy.mock.calls[0][0]).toBe('/api/portal/support/bootstrap');
  });

  it('loads authenticated portal-user state with one aggregate request', async () => {
    const { portal } = await import('./portal.js');

    await portal.getUserBootstrap('support');

    expect(fetchSpy).toHaveBeenCalledOnce();
    expect(fetchSpy.mock.calls[0][0]).toBe('/api/portal/support/user-bootstrap');
  });

  it('scopes portal asset search to the query and the field set', async () => {
    const { portal } = await import('./portal.js');

    await portal.searchAssets('support', { query: 'bearing', assetSetId: 4, limit: 10 });

    expect(fetchSpy).toHaveBeenCalledOnce();
    expect(fetchSpy.mock.calls[0][0]).toBe(
      '/api/portal/support/assets/search?q=bearing&asset_set_id=4&limit=10'
    );
  });

  it('drives asset custom fields by field id so the server owns the query', async () => {
    const { portal } = await import('./portal.js');

    await portal.searchAssets('support', { fieldId: 12, query: 'bearing' });

    expect(fetchSpy).toHaveBeenCalledOnce();
    expect(fetchSpy.mock.calls[0][0]).toBe(
      '/api/portal/support/assets/search?field_id=12&q=bearing&limit=20'
    );
  });

  it('omits empty asset search parameters', async () => {
    const { portal } = await import('./portal.js');

    await portal.searchAssets('support');

    expect(fetchSpy).toHaveBeenCalledOnce();
    expect(fetchSpy.mock.calls[0][0]).toBe('/api/portal/support/assets/search?limit=20');
  });
});
