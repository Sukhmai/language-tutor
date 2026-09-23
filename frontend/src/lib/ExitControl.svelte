<script lang="ts">
	let {
		label,
		href,
		onclick,
		ariaLabel,
		bare = false
	}: {
		label: string;
		href?: string;
		onclick?: () => void;
		// Accessible name when `label` is a glyph rather than words (e.g. "✕").
		ariaLabel?: string;
		// Icon-only chrome (no pill border/padding) for a runner header's close
		// glyph, vs. the default bordered pill used elsewhere.
		bare?: boolean;
	} = $props();
</script>

{#if href}
	<a class="exit" class:bare {href} aria-label={ariaLabel}>{label}</a>
{:else}
	<button type="button" class="exit" class:bare {onclick} aria-label={ariaLabel}>{label}</button>
{/if}

<style>
	.exit {
		font-family: var(--font-mono);
		font-size: 0.75rem;
		letter-spacing: 0.04em;
		text-transform: uppercase;
		color: var(--sub-color);
		border: 1px solid var(--sub-color);
		border-radius: 4px;
		padding: 4px 9px;
		background: none;
		text-decoration: none;
		cursor: pointer;
	}

	.exit:hover {
		color: var(--error-color);
		border-color: var(--error-color);
	}

	.exit:focus-visible {
		outline: 1px solid var(--main-color);
		outline-offset: 2px;
	}

	.exit.bare {
		border: 0;
		padding: 0;
		font-size: 0.875rem;
	}
</style>
