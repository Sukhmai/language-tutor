<script lang="ts">
	import { goto } from '$app/navigation';

	let {
		label,
		href,
		onclick,
		ariaLabel,
		bare = false,
		escape = true
	}: {
		label: string;
		href?: string;
		onclick?: () => void;
		// Accessible name when `label` is a glyph rather than words (e.g. "✕").
		ariaLabel?: string;
		// Icon-only chrome (no pill border/padding) for a runner header's close
		// glyph, vs. the default bordered pill used elsewhere.
		bare?: boolean;
		// Escape triggers the same exit as clicking. Every screen takeover mounts
		// exactly one ExitControl, so the key lives here rather than in each screen.
		escape?: boolean;
	} = $props();

	// An open menu/dialog owns its own Escape; don't also leave the screen.
	const OWNS_ESCAPE = '[aria-expanded="true"], [aria-modal="true"], [role="dialog"], [role="menu"], [role="listbox"]';

	function onWindowKeydown(event: KeyboardEvent) {
		if (!escape || event.key !== 'Escape' || event.defaultPrevented) return;
		if (event.ctrlKey || event.metaKey || event.altKey || event.shiftKey || event.isComposing) return;
		const active = document.activeElement;
		if (event.target instanceof Element && event.target.closest(OWNS_ESCAPE)) return;
		if (active?.closest(OWNS_ESCAPE)) return;
		event.preventDefault();
		if (href) void goto(href);
		else onclick?.();
	}
</script>

<svelte:window onkeydown={onWindowKeydown} />

{#snippet icon()}
	{#if !bare}
		<svg viewBox="0 0 24 24" width="11" height="11" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" aria-hidden="true"><path d="M5 5l14 14M19 5L5 19" /></svg>
	{/if}
{/snippet}

{#if href}
	<a class="exit" class:bare {href} aria-label={ariaLabel}>{@render icon()}{label}</a>
{:else}
	<button type="button" class="exit" class:bare {onclick} aria-label={ariaLabel}>{@render icon()}{label}</button>
{/if}

<style>
	.exit {
		display: inline-flex;
		align-items: center;
		gap: 6px;
		height: 30px;
		padding: 0 12px;
		font-family: var(--font-mono);
		font-size: var(--text-label-md);
		font-weight: 600;
		letter-spacing: var(--tracking-label);
		text-transform: uppercase;
		color: var(--text-color);
		background: var(--sub-alt-color);
		border: 1px solid color-mix(in srgb, var(--sub-color) 40%, transparent);
		border-radius: var(--radius-sm);
		text-decoration: none;
		cursor: pointer;
	}

	.exit:hover {
		border-color: var(--main-color);
	}

	.exit:focus-visible {
		outline: var(--focus-ring);
		outline-offset: var(--focus-offset);
	}

	.exit.bare {
		height: auto;
		background: none;
		border: 0;
		padding: 0;
		font-size: var(--text-body-md);
	}
</style>
