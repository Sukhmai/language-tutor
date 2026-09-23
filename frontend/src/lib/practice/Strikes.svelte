<script lang="ts">
	import { m } from '$lib/paraglide/messages.js';

	// Three strike squares: remaining = filled --main-color, lost = a
	// transparent square with a red border and a red x. Shared by the rail's
	// resumed Trivia slot, the hub's active-run state, the runner header, and
	// the recap head.
	let {
		remaining,
		size = '13px'
	}: {
		remaining: number;
		size?: string;
	} = $props();
</script>

<div class="strikes" style={`--sq:${size}`} role="img" aria-label={m.triviaStrikesRemaining({ remaining })}>
	{#each { length: 3 } as _, i (i)}
		<span class="sq" class:lost={i >= remaining}>{#if i >= remaining}✕{/if}</span>
	{/each}
</div>

<style>
	.strikes {
		display: flex;
		gap: 5px;
		flex: none;
	}

	.sq {
		width: var(--sq);
		height: var(--sq);
		border-radius: 2px;
		background: var(--main-color);
		display: grid;
		place-items: center;
		font: 600 10px/11px var(--font-mono);
		color: var(--error-color);
	}

	.sq.lost {
		background: transparent;
		border: 1px solid var(--error-color);
	}
</style>
