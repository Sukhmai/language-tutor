<script lang="ts">
	// Phrase-action glyphs shared by the desktop SelectionRibbon and mobile
	// GlossInspector. The mobile inspector also retains its grammar action.
	import type { SelectionAction } from '$lib/selection.svelte';

	let { name }: { name: SelectionAction } = $props();
</script>

<svg class="ico" viewBox="0 0 16 16" aria-hidden="true">
	{#if name === 'listen'}
		<path d="M2.5 6H5L8.5 3V13L5 10H2.5Z" />
		<path d="M11 5.4C12.6 7.4 12.6 8.6 11 10.6" />
		<path d="M12.7 3.8C15.1 6.4 15.1 9.6 12.7 12.2" />
	{:else if name === 'shadow'}
		<path d="M8 2.5A1.9 1.9 0 0 1 9.9 4.4V7.4A1.9 1.9 0 0 1 6.1 7.4V4.4A1.9 1.9 0 0 1 8 2.5Z" />
		<path d="M4.6 7.4A3.4 3.4 0 0 0 11.4 7.4" />
		<path d="M8 10.8V13.4" />
		<path d="M6 13.5H10" />
	{:else if name === 'translate'}
		<path d="M2.5 5.5H10.5" />
		<path d="M8 3L10.5 5.5L8 8" />
		<path d="M13.5 10.5H5.5" />
		<path d="M8 8L5.5 10.5L8 13" />
	{:else if name === 'grammar'}
		<path d="M4 3.7H12" />
		<path d="M4 6.6H12" />
		<path d="M4 9.4H9" />
		<path d="M4 12.3H10.5" />
	{:else if name === 'ask'}
		<path d="M3 3.5H13V10.5H7L4.5 13V10.5H3Z" />
		<path d="M6.6 6A1.5 1.5 0 0 1 9.4 6.6C9.4 7.6 8 7.7 8 8.6" />
		<path d="M8 10.2H8.01" />
	{/if}
</svg>

<style>
	.ico {
		width: 15px;
		height: 15px;
		fill: none;
		stroke: currentColor;
		stroke-width: 1.3;
		stroke-linecap: round;
		stroke-linejoin: round;
	}
</style>
