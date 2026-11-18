<script lang="ts">
	import { page } from '$app/state';
	import { m } from '$lib/paraglide/messages.js';
	import { rememberReturnTo } from '$lib/returnTo';

	let { variant = 'rail' }: { variant?: 'rail' | 'bottom' } = $props();

	const area = $derived(
		page.url.pathname.startsWith('/vocab')
			? 'vocab'
			: page.url.pathname.startsWith('/practice')
				? 'practice'
				: 'read'
	);

	function rememberReadingContext() {
		if (area === 'read') {
			rememberReturnTo(page.url.pathname + page.url.search);
		}
	}
</script>

<nav class:bottom={variant === 'bottom'} class:rail={variant === 'rail'} aria-label={m.appNavigationLabel()}>
	<a href="/read" class:active={area === 'read'} aria-current={area === 'read' ? 'page' : undefined}>
		<svg viewBox="0 0 20 20" aria-hidden="true">
			<path d="M3.25 4.25c2.3-.55 4.5-.18 6.75 1.15v10.35c-2.25-1.33-4.45-1.7-6.75-1.15V4.25Z" />
			<path d="M16.75 4.25c-2.3-.55-4.5-.18-6.75 1.15v10.35c2.25-1.33 4.45-1.7 6.75-1.15V4.25Z" />
		</svg>
		<span>{m.navReadLabel()}</span>
	</a>

	<a href="/vocab" class:active={area === 'vocab'} aria-current={area === 'vocab' ? 'page' : undefined}>
		<svg viewBox="0 0 20 20" aria-hidden="true">
			<rect x="3.25" y="4.25" width="10.5" height="8.5" rx="1.25" />
			<path d="M6.25 7.25h4.5M6.25 9.75h3" />
			<path d="M6.25 15.75h8.5a2 2 0 0 0 2-2V7.25" />
		</svg>
		<span>{m.vocabLabel()}</span>
	</a>

	<a
		href="/practice"
		class:active={area === 'practice'}
		aria-current={area === 'practice' ? 'page' : undefined}
		onclick={rememberReadingContext}
	>
		<svg viewBox="0 0 20 20" aria-hidden="true">
			<path d="M15.8 7.25A6.5 6.5 0 1 0 16 12" />
			<path d="m12.75 4.25 3.25 3 1-4.25" />
			<path d="M7.25 10h5.5M10 7.25v5.5" />
		</svg>
		<span>{m.practiceLabel()}</span>
	</a>
</nav>

{#if variant === 'bottom'}<div class="bottom-spacer" aria-hidden="true"></div>{/if}

<style>
	nav {
		font-family: var(--font-body);
	}

	a {
		position: relative;
		display: flex;
		align-items: center;
		color: color-mix(in srgb, var(--text-color) 72%, var(--sub-color));
		text-decoration: none;
	}

	a:hover,
	a:focus-visible,
	a.active {
		color: var(--text-color);
	}

	a:focus-visible {
		outline: var(--focus-ring);
		outline-offset: var(--focus-offset);
	}

	svg {
		flex: 0 0 auto;
		fill: none;
		stroke: currentColor;
		stroke-width: 1.35;
		stroke-linecap: round;
		stroke-linejoin: round;
	}

	.rail {
		display: flex;
		flex: 0 0 auto;
		flex-direction: column;
		gap: 0.2rem;
		padding: 0 0 1rem;
		margin-bottom: 1rem;
		border-bottom: 1px solid color-mix(in srgb, var(--sub-color) 34%, transparent);
	}

	.rail a {
		gap: 0.75rem;
		min-height: 2.5rem;
		padding: 0.45rem 0.6rem;
		border-radius: var(--radius-sm);
		font-size: var(--text-body-md);
	}

	.rail a::before {
		position: absolute;
		top: 0.5rem;
		bottom: 0.5rem;
		left: -1px;
		width: 2px;
		background: var(--main-color);
		content: '';
		opacity: 0;
	}

	.rail a:hover {
		background: color-mix(in srgb, var(--bg-color) 32%, transparent);
	}

	.rail a.active {
		background: color-mix(in srgb, var(--bg-color) 48%, transparent);
	}

	.rail a.active::before {
		opacity: 1;
	}

	.rail svg {
		width: 1.15rem;
		height: 1.15rem;
	}

	.bottom,
	.bottom-spacer {
		display: none;
	}

	@media (max-width: 700px) {
		.rail {
			display: none;
		}

		.bottom {
			position: fixed;
			right: 0;
			bottom: 0;
			left: 0;
			z-index: 40;
			display: grid;
			grid-template-columns: repeat(3, 1fr);
			height: var(--app-nav-mobile-height);
			padding: 5px 8px env(safe-area-inset-bottom, 0);
			border-top: 1px solid color-mix(in srgb, var(--sub-color) 55%, transparent);
			background: color-mix(in srgb, var(--bg-color) 96%, transparent);
			backdrop-filter: blur(12px);
		}

		.bottom a {
			flex-direction: column;
			justify-content: center;
			gap: 2px;
			min-width: 0;
			border-radius: var(--radius-sm);
			font-family: var(--font-body);
			font-size: var(--text-label-md);
		}

		.bottom a::after {
			position: absolute;
			top: 0;
			left: 50%;
			width: 1.5rem;
			height: 2px;
			background: var(--main-color);
			content: '';
			opacity: 0;
			transform: translateX(-50%);
		}

		.bottom a.active::after {
			opacity: 1;
		}

		.bottom svg {
			width: 1.25rem;
			height: 1.25rem;
		}

		.bottom-spacer {
			display: block;
			height: var(--app-nav-mobile-height);
		}
	}
</style>
