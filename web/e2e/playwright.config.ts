import { defineConfig, devices } from '@playwright/test';

// Runs against a FamilyHub server started in dev auth mode (see the e2e job in CI).
export default defineConfig({
	testDir: '.',
	timeout: 60_000,
	expect: { timeout: 15_000 },
	retries: process.env.CI ? 1 : 0,
	reporter: process.env.CI ? [['list'], ['html', { open: 'never', outputFolder: '../playwright-report' }]] : 'list',
	use: {
		...devices['Pixel 7'],
		baseURL: process.env.E2E_BASE_URL ?? 'http://localhost:8080',
		locale: 'en-US',
		trace: 'retain-on-failure'
	}
});
