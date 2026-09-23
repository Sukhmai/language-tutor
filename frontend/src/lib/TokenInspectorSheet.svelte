<script lang="ts">
	// Generic mobile host for tappable words outside the full reader. The
	// reader keeps ReaderStudySheet because it also owns coverage, phrase
	// actions, and the study pool; all other routes only need the word inspector.
	import BottomSheet from '$lib/BottomSheet.svelte';
	import GlossInspector from '$lib/GlossInspector.svelte';
	import { readerUi } from '$lib/readerUi.svelte';
</script>

<BottomSheet
	detent={readerUi.sheetDetent}
	onDetent={(detent) => readerUi.setDetent(detent)}
	onHeight={(px) => readerUi.setSheetHeight(px)}
	minDetent="retracted"
>
	{#snippet peek()}<span class="peek-spacer" aria-hidden="true"></span>{/snippet}
	<GlossInspector />
</BottomSheet>

<style>
	.peek-spacer {
		display: block;
		height: 1px;
	}
</style>
