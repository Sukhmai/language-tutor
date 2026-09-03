import { defineConfig } from 'vitest/config';

// Standalone from vite.config.ts: the unit suite covers pure modules only
// (no SvelteKit plugin, no browser env), so the shadow-feedback logic can be
// tested without spinning up the app.
export default defineConfig({
	test: {
		include: ['src/**/*.test.ts'],
		environment: 'node'
	}
});
