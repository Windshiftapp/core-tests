import { test as base, vi } from 'vitest';

function requestKey(method, input) {
  const url = new URL(input, window.location.href);
  url.searchParams.sort();
  url.hash = '';
  return `${method.toUpperCase()} ${url.href}`;
}

// Mock only HTTP. Routes include method, origin, path, and query parameters.
export function createHttpMock() {
  const routes = new Map();
  const failures = [];
  const requests = [];

  function fail(message) {
    const error = new Error(message);
    failures.push(error);
    throw error;
  }

  const fetch = vi.spyOn(globalThis, 'fetch').mockImplementation(async (input, init) => {
    const request = new Request(
      input instanceof Request ? input : new URL(input, window.location.href),
      init
    );
    requests.push(request.clone());
    const key = requestKey(request.method, request.url);
    const handler = routes.get(key);
    if (!handler) return fail(`Unhandled HTTP request: ${key}`);
    request.signal.throwIfAborted();

    return new Promise((resolve, reject) => {
      const abort = () => reject(request.signal.reason);
      request.signal.addEventListener('abort', abort, { once: true });
      Promise.resolve()
        .then(() => handler(request))
        .then((response) => {
          if (!(response instanceof Response)) {
            return fail(`HTTP handler must return a Response: ${key}`);
          }
          resolve(response);
        })
        .catch((error) => {
          if (!failures.includes(error)) failures.push(error);
          reject(error);
        })
        .finally(() => request.signal.removeEventListener('abort', abort));
    });
  });

  return {
    fetch,
    requests,
    route(method, url, handler) {
      const mock = vi.fn(handler);
      routes.set(requestKey(method, url), mock);
      return mock;
    },
    json(method, url, body, init) {
      return this.route(method, url, () => Response.json(body, init));
    },
    verify() {
      if (failures.length) {
        throw new AggregateError(failures, failures.map((error) => error.message).join('\n'));
      }
    },
    restore() {
      fetch.mockRestore();
    },
  };
}

export const test = base.extend({
  // biome-ignore lint/correctness/noEmptyPattern: This fixture has no dependencies.
  http: async ({}, use) => {
    const http = createHttpMock();
    try {
      await use(http);
    } finally {
      http.restore();
      http.verify();
    }
  },
});
