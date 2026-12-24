import { vi } from 'vitest';

export function installBackgroundSyncEnvironment() {
  let hidden = false;
  let online = true;
  vi.spyOn(document, 'hidden', 'get').mockImplementation(() => hidden);
  vi.spyOn(document, 'visibilityState', 'get').mockImplementation(() =>
    hidden ? 'hidden' : 'visible'
  );
  vi.spyOn(navigator, 'onLine', 'get').mockImplementation(() => online);
  return {
    visibility(value) {
      hidden = value;
      document.dispatchEvent(new Event('visibilitychange'));
    },
    connectivity(value) {
      online = value;
      window.dispatchEvent(new Event(value ? 'online' : 'offline'));
    },
  };
}
