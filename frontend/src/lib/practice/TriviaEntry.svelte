<script lang="ts">
	import { goto } from '$app/navigation';
	import { m } from '$lib/paraglide/messages.js';
	import RunTiles, { type TriviaOutcome } from '$lib/practice/RunTiles.svelte';
	import Strikes from '$lib/practice/Strikes.svelte';
	import type { TriviaRun, TriviaRunSummary } from '$lib/gen/trivia/v1/trivia_pb';

	let {
		lastRun,
		active,
		personalBest = 0
	}: {
		lastRun?: TriviaRunSummary;
		active?: TriviaRun;
		personalBest?: number;
	} = $props();

	const isFirstTime = $derived(!lastRun && !active);
	const isActive = $derived(!!active);
	const history = $derived(
		(isActive ? (active?.history ?? []) : (lastRun?.history ?? [])) as TriviaOutcome[]
	);
	const solvedCount = $derived(isActive ? (active?.solvedCount ?? 0) : (lastRun?.solvedCount ?? 0));

	function enter() {
		goto('/practice/trivia');
	}
</script>

<button type="button" class="entry" class:active={isActive} onclick={enter}>
	<span class="left">
		<span class="eyebrow"><i class="diamond" aria-hidden="true"></i>{m.triviaModeTitle()}</span>
		<span class="score">
			{#if !isFirstTime}
				<span class="count">{solvedCount}</span>
			{/if}
			{#if isActive}
				<Strikes remaining={active?.strikesRemaining ?? 3} />
			{:else if !isFirstTime}
				<span class="best">▲{personalBest}</span>
			{/if}
		</span>
	</span>
	<span class="strip">
		<RunTiles
			{history}
			pendingCount={isFirstTime ? 12 : 0}
			showCurrent
			height="14px"
			gap="3px"
		/>
	</span>
	<span class="play" aria-hidden="true">▶</span>
</button>

<style>
	.entry {
		display: grid;
		grid-template-columns: auto minmax(0, 1fr) auto;
		align-items: center;
		gap: 1.5rem;
		width: 100%;
		padding: 1.125rem 1.25rem;
		border: 1.5px dashed var(--main-color);
		border-radius: 4px;
		background: transparent;
		color: var(--text-color);
		text-align: left;
		font: inherit;
		cursor: pointer;
	}

	.entry:hover {
		border-style: solid;
		background: color-mix(in srgb, var(--main-color) 6%, transparent);
	}

	.entry.active {
		border-style: solid;
		background: color-mix(in srgb, var(--main-color) 6%, transparent);
	}

	.left {
		display: flex;
		flex-direction: column;
		gap: 0.375rem;
	}

	.eyebrow {
		display: flex;
		align-items: center;
		gap: 0.5rem;
		font-family: var(--font-mono);
		font-size: 0.65625rem;
		letter-spacing: 0.1em;
		text-transform: uppercase;
		color: var(--main-color);
	}

	.diamond {
		width: 7px;
		height: 7px;
		flex: none;
		background: var(--main-color);
		transform: rotate(45deg);
	}

	.score {
		display: flex;
		align-items: baseline;
		gap: 0.625rem;
	}

	.count {
		font-family: var(--font-display);
		font-size: 2.25rem;
		font-weight: 400;
		line-height: 0.9;
		letter-spacing: -0.02em;
	}

	.best {
		font-family: var(--font-mono);
		font-size: 0.75rem;
		font-weight: 600;
		color: var(--sub-color);
	}

	.strip {
		display: flex;
		min-width: 0;
	}

	.play {
		display: grid;
		width: 40px;
		height: 40px;
		flex: none;
		place-items: center;
		padding: 0 0 0 2px;
		border-radius: 50%;
		background: var(--main-color);
		color: var(--bg-color);
		font-size: 0.75rem;
	}

	@media (max-width: 700px) {
		.entry {
			grid-template-columns: 1fr auto;
			grid-template-areas: 'left play' 'strip strip';
			row-gap: 0.875rem;
		}

		.left {
			grid-area: left;
		}
		.strip {
			grid-area: strip;
		}
		.play {
			grid-area: play;
			width: 44px;
			height: 44px;
		}
	}
</style>
