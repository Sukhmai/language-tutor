<script lang="ts">
	import { m } from '$lib/paraglide/messages.js';

	// One tile per trivia question: green = solved, red = missed/passed
	// (no_buzz and wrong render identically here -- the ledger's mark glyph is
	// what tells those apart), dashed = the question in progress, muted = not
	// reached yet. Shared by the rail's Trivia slot/run rows, the hub entry,
	// the runner header, and the run recap.
	export type TriviaOutcome = 'correct' | 'wrong' | 'no_buzz';

	let {
		history = [],
		pendingCount = 0,
		showCurrent = false,
		height = '10px',
		gap = '3px',
		grow = true
	}: {
		history: TriviaOutcome[];
		// Trailing muted tiles to pad the strip out to a fixed length.
		pendingCount?: number;
		// One dashed tile after `history` for the question in progress.
		showCurrent?: boolean;
		height?: string;
		gap?: string;
		// flex:1 per tile (fills the row) vs. a fixed square per tile.
		grow?: boolean;
	} = $props();

	const solved = $derived(history.filter((o) => o === 'correct').length);
</script>

<div
	class="tiles"
	style={`--tile-h:${height};--tile-gap:${gap}`}
	role="img"
	aria-label={m.triviaTilesSummary({ solved, total: history.length })}
>
	{#each history as outcome, i (i)}
		<i class="tile" class:grow class:correct={outcome === 'correct'} class:missed={outcome !== 'correct'}
		></i>
	{/each}
	{#if showCurrent}
		<i class="tile current" class:grow></i>
	{/if}
	{#each { length: Math.max(pendingCount, 0) } as _, i (i)}
		<i class="tile pending" class:grow></i>
	{/each}
</div>

<style>
	.tiles {
		display: flex;
		align-items: center;
		gap: var(--tile-gap);
		min-width: 0;
	}

	.tile {
		height: var(--tile-h);
		width: var(--tile-h);
		min-width: 0;
		border-radius: 1px;
		background: color-mix(in srgb, var(--sub-color) 30%, var(--bg-color));
		transition:
			background 0.3s ease,
			border-color 0.3s ease;
	}

	.tile.grow {
		flex: 1;
		width: auto;
	}

	.tile.correct {
		background: var(--label-number);
	}

	.tile.missed {
		background: var(--error-color);
	}

	.tile.current {
		background: transparent;
		border: 1.5px dashed var(--main-color);
	}

	.tile.pending {
		background: color-mix(in srgb, var(--sub-color) 30%, var(--bg-color));
	}
</style>
