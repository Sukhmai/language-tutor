<script lang="ts">
	// An empty strip of `max(best+1, minSlots)` segments marking the slot that
	// would beat your personal best -- the rail's fresh Trivia slot and the
	// recap's "start a new run" chain block both use this, distinct from
	// RunTiles because it marks a target, not a solved/missed history.
	let {
		best,
		minSlots = 12,
		height = '3px',
		gap = '1.5px'
	}: {
		best: number;
		minSlots?: number;
		height?: string;
		gap?: string;
	} = $props();

	const slots = $derived(Math.max(best + 1, minSlots));
</script>

<div class="strip" style={`--h:${height};--gap:${gap}`}>
	{#each { length: slots } as _, i (i)}
		<i class="seg" class:target={i === best}></i>
	{/each}
</div>

<style>
	.strip {
		display: flex;
		gap: var(--gap);
		width: 100%;
	}

	.seg {
		flex: 1;
		height: var(--h);
		border-radius: 1px;
		background: color-mix(in srgb, var(--sub-color) 30%, var(--bg-color));
	}

	.seg.target {
		background: var(--main-color);
	}
</style>
