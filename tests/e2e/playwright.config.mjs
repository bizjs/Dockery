import { defineConfig } from '@playwright/test';

if (!process.env.DOCKERY_E2E_URL) {
  throw new Error('Start the isolated Dockery stack with make test-e2e.');
}

export default defineConfig({
  testDir: './browser',
  workers: 1,
  timeout: 60_000,
  expect: { timeout: 10_000 },
  use: {
    baseURL: process.env.DOCKERY_E2E_URL,
    locale: 'en-US',
    trace: 'retain-on-failure',
  },
});
