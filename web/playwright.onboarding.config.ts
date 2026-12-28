import { defineConfig, devices } from '@playwright/test'

export default defineConfig({
  testDir: './e2e',
  testMatch: 'onboarding-live.spec.ts',
  fullyParallel: false,
  workers: 1,
  retries: 0,
  use: { baseURL: process.env.GITHUB_UI_BASE_URL, trace: 'off' },
  projects: [
    {
      name: 'desktop',
      use: { ...devices['Desktop Chrome'], viewport: { width: 1440, height: 1000 } },
    },
    { name: 'mobile', use: { ...devices['Pixel 7'] } },
  ],
})
