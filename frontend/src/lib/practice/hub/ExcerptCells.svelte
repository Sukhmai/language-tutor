<script lang="ts">
	import { formatClock } from '$lib/formatClock';
	import { GOOD_SCORE, type LibraryExcerpt } from '$lib/practice/library';

	// One cell per excerpt: its score once done, "…" while unfinished, else
	// its number. "grid" stretches across the Continue card with start times
	// under each cell; "row" is the video cards' fixed-size strip.
	let { excerpts, layout = 'row' }: { excerpts: LibraryExcerpt[]; layout?: 'grid' | 'row' } =
		$props();

	function tone(e: LibraryExcerpt): string {
		if (e.state === 'done') return (e.correct ?? 0) >= GOOD_SCORE ? 'good' : 'weak';
		return e.state;
	}

	function text(e: LibraryExcerpt): string {
		if (e.state === 'done') return String(e.correct ?? 0);
		if (e.state === 'active') return '…';
		return String(e.index);
	}
</script>

<div class="cells {layout}" style={layout === 'grid' ? `--n:${excerpts.length}` : undefined}>
	{#each excerpts as e (e.tokenStart)}
		<span class="cell-wrap">
			<span class="cell {tone(e)}">{text(e)}</span>
			{#if layout === 'grid'}
				<span class="time">{e.hasAudio ? formatClock(e.startMillis) : ''}</span>
			{/if}
		</span>
	{/each}
</div>

<style>
	.cells.grid {
		display: grid;
		grid-template-columns: repeat(var(--n), minmax(0, 1fr));
		gap: var(--cells-gap, 4px);
	}

	.cells.row {
		display: flex;
		flex-wrap: wrap;
		gap: 3px;
	}

	.cell-wrap {
		display: flex;
		flex-direction: column;
		align-items: center;
		gap: 4px;
		min-width: 0;
	}

	.cell {
		display: grid;
		place-items: center;
		border-radius: var(--radius-xs);
		font-family: var(--font-mono);
		font-weight: 600;
	}

	.grid .cell {
		width: 100%;
		height: var(--cell-height, 26px);
		font-size: var(--text-label-md);
	}

	.row .cell {
		width: 18px;
		height: 18px;
		font-size: var(--text-label-sm);
	}

	.cell.good {
		background: color-mix(in srgb, var(--success-color) 22%, var(--bg-color));
		color: var(--success-color);
	}

	.cell.weak {
		background: color-mix(in srgb, var(--label-tense) 22%, var(--bg-color));
		color: var(--label-tense);
	}

	.cell.active {
		background: var(--bg-color);
		box-shadow: inset 0 0 0 1px var(--main-color);
		color: var(--main-color);
	}

	.cell.next {
		background: transparent;
		box-shadow: inset 0 0 0 1px var(--main-color);
		color: var(--main-color);
	}

	.cell.later {
		background: color-mix(in srgb, var(--sub-color) 14%, var(--bg-color));
		color: color-mix(in srgb, var(--sub-color) 80%, var(--bg-color));
	}

	.time {
		font-family: var(--font-mono);
		font-size: var(--text-label-sm);
		color: var(--sub-color);
	}
</style>
