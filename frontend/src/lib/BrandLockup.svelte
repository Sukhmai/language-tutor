<script lang="ts">
	import BrandMark from './BrandMark.svelte';

	// mark + wordmark. Rendered as a plain <span>, never a link: an underlined
	// wordmark in chrome already reads as a hyperlink, so it gets no hover
	// change. If a container should navigate home, highlight the whole row.
	//
	// The wordmark is live text — it restyles with the theme along with the
	// rest of the UI, and it names the app for assistive tech, so the mark
	// beside it stays decorative (BrandMark's default aria-hidden).

	interface Props {
		/** mark square size in px */
		size?: number;
		/** css font-size for the wordmark */
		wordmarkSize?: string;
		/** gap between mark and wordmark */
		gap?: string;
		/** glyph + rule colour, forwarded to BrandMark */
		glyph?: string;
		/** the square is optional next to the wordmark — the rule already marks it */
		showMark?: boolean;
	}

	let {
		size = 20,
		wordmarkSize = '1.125rem',
		gap = '0.625rem',
		glyph = 'var(--bg-color)',
		showMark = true
	}: Props = $props();
</script>

<span class="brand-lockup" style="gap: {gap}">
	{#if showMark}<BrandMark {size} {glyph} />{/if}
	<span class="wordmark" style="font-size: {wordmarkSize}">amari</span>
</span>

<style>
	.brand-lockup {
		display: inline-flex;
		align-items: center;
	}
	.wordmark {
		font-family: var(--font-display);
		font-weight: 400;
		letter-spacing: 0.01em;
		line-height: 1;
		/* Optical centring: "amari" is pure x-height mass -- no caps, ascenders or
		   descenders -- so font-metric centring (align-items: center) lands it low
		   against the mark. Ride it up until the x-height band splits the square;
		   em keeps it right at every wordmarkSize. */
		transform: translateY(-0.13em);
		color: var(--text-color);
		text-decoration: underline;
		text-decoration-color: var(--sub-color);
		text-decoration-thickness: 2px;
		text-underline-offset: 3px;
	}
</style>
