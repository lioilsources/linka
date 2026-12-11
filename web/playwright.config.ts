import { defineConfig, devices } from '@playwright/test';

export default defineConfig({
	testDir: 'e2e',
	testMatch: '**/*.e2e.ts',
	timeout: 120_000,
	fullyParallel: false,
	workers: 1,
	reporter: [['list']],
	use: { baseURL: 'http://localhost:4173', ...devices['Desktop Chrome'] },
	webServer: { command: 'npm run preview -- --port 4173 --strictPort', port: 4173, reuseExistingServer: true }
});
