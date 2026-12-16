import { afterEach, vi } from 'vitest';

const intervals = new Set();
const originalSetInterval = globalThis.setInterval;
const originalClearInterval = globalThis.clearInterval;

// The Vue app starts a notification polling timer on mount. Track it so each
// test can tear down its instance without leaking timers into the next one.
globalThis.setInterval = (fn, delay, ...args) => {
  const id = originalSetInterval(fn, delay, ...args);
  intervals.add(id);
  return id;
};

afterEach(() => {
  for (const id of intervals) {
    originalClearInterval(id);
  }
  intervals.clear();
  globalThis.setInterval = (fn, delay, ...args) => {
    const id = originalSetInterval(fn, delay, ...args);
    intervals.add(id);
    return id;
  };
  document.body.innerHTML = '';
  localStorage.clear();
  delete globalThis.fetch;
  vi.restoreAllMocks();
});
