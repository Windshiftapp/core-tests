import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { milestones } from '../lib/api/planning.js';
import { createHttpMock } from './http.js';

describe('HTTP test boundary', () => {
  let http;
  beforeEach(() => {
    http = createHttpMock();
  });
  afterEach(() => http.restore());

  it('runs the real client and captures its serialized request', async () => {
    http.json(
      'POST',
      '/api/v2/workspaces/7/milestones',
      { data: { id: 9, name: 'Release' } },
      {
        status: 201,
      }
    );

    await expect(milestones.create({ workspace_id: 7, name: 'Release' })).resolves.toEqual({
      id: 9,
      name: 'Release',
    });
    expect(http.requests).toHaveLength(1);
    const [request] = http.requests;
    expect(http.fetch.mock.calls[0][1].credentials).toBe('same-origin');
    expect(request.headers.get('Content-Type')).toBe('application/json');
    await expect(request.json()).resolves.toEqual({ name: 'Release' });
    http.verify();
  });

  it('lets the real client decode a permission denial', async () => {
    http.json(
      'POST',
      '/api/v2/milestones/9/page-links',
      {
        error: { code: 'forbidden', message: 'Workspace access denied' },
      },
      { status: 403 }
    );

    await expect(milestones.linkPage(9, 42)).rejects.toMatchObject({
      status: 403,
      code: 'forbidden',
      message: 'Workspace access denied',
    });
    http.verify();
  });

  it('matches query parameters independent of order and returns fresh response bodies', async () => {
    http.json('GET', '/api/v2/milestones/9/activity?page_size=50&page=1', {
      data: { entries: [{ id: 1 }], has_more: true },
    });

    for (let attempt = 0; attempt < 2; attempt++) {
      await expect(milestones.getActivity(9)).resolves.toEqual({
        entries: [{ id: 1 }],
        hasMore: true,
      });
    }
    expect(http.requests).toHaveLength(2);
    http.verify();
  });

  it.each([
    ['POST', '/api/v2/workspaces/7/pages?q=spec'],
    ['GET', '/api/v2/workspaces/8/pages?q=spec'],
    ['GET', '/api/v2/workspaces/7/pages?q=other'],
    ['GET', 'https://other.example/api/v2/workspaces/7/pages?q=spec'],
  ])('reports an unmatched %s %s even if the caller catches it', async (method, url) => {
    http.json('GET', '/api/v2/workspaces/7/pages?q=spec', { data: [] });

    await expect(fetch(url, { method })).rejects.toThrow('Unhandled HTTP request:');

    expect(() => http.verify()).toThrow('Unhandled HTTP request:');
    expect(http.requests).toHaveLength(1);
  });

  it('reports a handler assertion even if application code catches the rejection', async () => {
    http.route('GET', '/api/v2/milestones/9', () => {
      expect('unexpected value').toBe('required value');
    });

    await expect(milestones.get(9)).rejects.toMatchObject({ code: 'NETWORK_ERROR' });
    expect(() => http.verify()).toThrow('required value');
  });

  it('rejects a handler that accidentally returns undefined', async () => {
    http.route('GET', '/api/v2/milestones/9', vi.fn());

    await expect(milestones.get(9)).rejects.toMatchObject({ code: 'NETWORK_ERROR' });
    expect(() => http.verify()).toThrow('HTTP handler must return a Response:');
  });

  it('aborts a pending response without waiting for the handler', async () => {
    const response = Promise.withResolvers();
    const started = Promise.withResolvers();
    http.route('GET', '/pending', () => {
      started.resolve();
      return response.promise;
    });
    const controller = new AbortController();
    const pending = fetch('/pending', { signal: controller.signal });
    await started.promise;

    controller.abort();

    await expect(pending).rejects.toMatchObject({ name: 'AbortError' });
    expect(http.requests[0].signal.aborted).toBe(true);
    response.resolve(Response.json({ done: true }));
    http.verify();
  });

  it('restores the previous fetch implementation', () => {
    http.restore();
    const original = globalThis.fetch;
    const isolated = createHttpMock();
    expect(globalThis.fetch).not.toBe(original);
    isolated.restore();
    expect(globalThis.fetch).toBe(original);
  });
});
