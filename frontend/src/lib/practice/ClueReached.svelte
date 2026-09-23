<script lang="ts">
	import { m } from '$lib/paraglide/messages.js';

	// 4 segments marking how many clues were revealed before the question
	// resolved -- fewer filled means an earlier buzz. Shared by the 2g
	// resolution detail and the recap ledger, where the fill color also
	// reflects the outcome (main for solved, error for missed, all pending
	// for passed).
	let {
		sentenceIndex,
		color = 'var(--main-color)',
		clueCount = 4
	}: {
		// 1-based index of the clue reached (0 = none, i.e. passed).
		sentenceIndex: number;
		color?: string;
		clueCount?: number;
	} = $props();
</script>

<div
	class="clue-reached"
	role="img"
	aria-label={m.triviaClueReachedSummary({ clue: sentenceIndex, total: clueCount })}
>
	{#each { length: clueCount } as _, i (i)}
		<i class="seg" style={i < sentenceIndex ? `background:${color}` : undefined}></i>
	{/each}
</div>

<style>
	.clue-reached {
		display: flex;
		gap: 2px;
	}

	.seg {
		width: 12px;
		height: 5px;
		background: color-mix(in srgb, var(--sub-color) 25%, var(--bg-color));
	}
</style>
