import adapter from '@sveltejs/adapter-node';
import { sveltekit } from '@sveltejs/kit/vite';
import { paraglideVitePlugin } from '@inlang/paraglide-js';
import { defineConfig } from 'vite';

export default defineConfig({
	plugins: [
		paraglideVitePlugin({
			project: './project.inlang',
			outdir: './src/lib/paraglide',
			// An explicit pick (cookie) wins; otherwise the browser's
			// Accept-Language. hooks.server.ts also derives a new guest's default
			// course from this same resolution, once, at guest creation.
			strategy: ['cookie', 'preferredLanguage', 'baseLocale']
		}),
		sveltekit({
			compilerOptions: {
				// Force runes mode for the project, except for libraries. Can be removed in svelte 6.
				runes: ({ filename }) =>
					filename.split(/[/\\]/).includes('node_modules') ? undefined : true
			},

			// adapter-node: production runs as a plain Node server in a container
			// behind Caddy (see DEPLOY.md). PORT/HOST come from the container env.
			adapter: adapter()
		})
	]
});
