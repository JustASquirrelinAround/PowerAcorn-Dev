import { defineConfig, devices } from '@playwright/test'

export default defineConfig({
  testDir: './tests',
  // The Go demo listens on port 8443 and issues one access code per process.
  workers: 1,
  timeout: 30_000,
  use: {
    baseURL: 'https://localhost:8443',
    ignoreHTTPSErrors: true,
    trace: 'retain-on-failure',
    screenshot: 'only-on-failure',
  },
  projects: [{
    name: 'chromium',
    use: {
      ...devices['Desktop Chrome'],
      launchOptions: { executablePath: process.env.PLAYWRIGHT_CHROMIUM_EXECUTABLE },
    },
  }],
})
