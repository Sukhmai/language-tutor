<script lang="ts">
	// The "saved word" mark: the display-face `a` wearing the same underline the
	// reader draws under a kept word (HoverToken.svelte .token — 2px rule at a
	// 1.5 offset ratio). Geometry is expressed against a 100-unit box, so one
	// definition covers 16px and 512px alike.
	//
	// The ground stays ink (#1c1c1a) in every theme — it matches the static
	// favicon, which can't follow --bg-color. Only the glyph + rule recolour,
	// via the `glyph` prop (default --bg-color; callers pass --sub-alt-color
	// when the mark sits on a rail/card rather than the page ground).

	interface Props {
		/** rendered square size in px */
		size?: number;
		/** colour of the letter and the underline rule */
		glyph?: string;
		/** when set, the mark stands for the name on its own: role="img" + label */
		label?: string;
	}

	let { size = 16, glyph = 'var(--bg-color)', label }: Props = $props();
</script>

<svg
	class="brand-mark"
	viewBox="0 0 100 100"
	width={size}
	height={size}
	role={label ? 'img' : undefined}
	aria-label={label}
	aria-hidden={label ? undefined : 'true'}
>
	{#if label}<title>{label}</title>{/if}
	<rect width="100" height="100" rx="19" fill="#1c1c1a" />
	<text x="50" y="58.3" text-anchor="middle" font-size="78" font-weight="600" fill={glyph}
		>a</text
	>
	<rect x="23" y="72.5" width="54" height="7.5" rx="1.5" fill={glyph} />
</svg>

<style>
	.brand-mark {
		display: block;
		flex: none;
	}
	.brand-mark text {
		font-family: var(--font-display);
		line-height: 1;
	}
</style>
