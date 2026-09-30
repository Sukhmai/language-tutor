<script lang="ts">
	// BrandMark's sibling for a course: the same ink square and underline
	// rule, carrying the learning-language code ("es", "en") in place of the
	// "a". Geometry is BrandMark's 100-unit box; the two-letter code sits
	// smaller and slightly lower so its x-height clears the rule.
	//
	// The ground stays ink (#1c1c1a) in every theme, as BrandMark's does.

	interface Props {
		/** lowercase learning-language code */
		code: string;
		/** rendered square size in px */
		size?: number;
		/** colour of the code and the underline rule */
		glyph?: string;
	}

	let { code, size = 22, glyph = 'var(--sub-alt-color)' }: Props = $props();
</script>

<svg class="course-mark" viewBox="0 0 100 100" width={size} height={size} aria-hidden="true">
	<rect width="100" height="100" rx="19" fill="#1c1c1a" />
	<text x="50" y="59" text-anchor="middle" font-size="54" font-weight="600" fill={glyph}
		>{code.toLowerCase()}</text
	>
	<rect x="23" y="72.5" width="54" height="7.5" rx="1.5" fill={glyph} />
</svg>

<style>
	.course-mark {
		display: block;
		flex: none;
	}
	.course-mark text {
		font-family: var(--font-display);
		line-height: 1;
	}
</style>
