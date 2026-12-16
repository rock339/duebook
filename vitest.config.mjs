import { defineConfig } from 'vitest/config';

export default defineConfig({
  test: {
    environment: 'jsdom',
    globals: true,
    include: ['web/tests/**/*.test.js'],
    setupFiles: ['web/tests/setup.js'],
    restoreMocks: true
  }
});
