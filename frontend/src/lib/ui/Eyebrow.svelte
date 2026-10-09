<script lang="ts">
	// Uppercase mono label. The only place label size/tracking/case is defined.
	// size:  sm (.625rem — section/stat labels) · md (.7rem — overlay titles)
	// tone:  sub (default) · main (overlay titles + live/actionable labels only)
	import type { Snippet } from 'svelte';

	type Props = {
		size?: 'sm' | 'md';
		tone?: 'sub' | 'main' | 'inherit';
		as?: string;
		children: Snippet;
		[attr: string]: unknown;
	};

	let { size = 'sm', tone = 'sub', as = 'p', children, ...rest }: Props = $props();
</script>

<svelte:element this={as} class="eyebrow {size} {tone}" {...rest}>{@render children()}</svelte:element>

<style>
	.eyebrow {
		display: flex;
		align-items: center;
		gap: 0.5rem;
		margin: 0;
		font-family: var(--font-mono);
		font-weight: 400;
		line-height: 1.3;
		letter-spacing: var(--tracking-label);
		text-transform: uppercase;
	}

	.sm {
		font-size: var(--text-label-sm);
	}

	.md {
		font-size: var(--text-label-md);
	}

	.sub {
		color: var(--sub-color);
	}

	.main {
		color: var(--main-color);
	}

	.inherit {
		color: inherit;
	}
</style>
