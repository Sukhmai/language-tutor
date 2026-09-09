<script lang="ts">
	import { m } from '$lib/paraglide/messages.js';
	import NextSetCard from '$lib/practice/NextSetCard.svelte';
	import RhythmChart from '$lib/practice/RhythmChart.svelte';
	import TierFlow from '$lib/practice/TierFlow.svelte';
	import PassagesInRotation from '$lib/practice/PassagesInRotation.svelte';
	import type { PageData } from './$types';

	let { data }: { data: PageData } = $props();

	// The rhythm's last row is today (the server builds the window ending on
	// the request-timezone's today), so it is the "sets today" count without a
	// second calendar computation here.
	const setsToday = $derived(data.rhythm?.days?.at(-1)?.setCount ?? 0);
	const rhythmDayCount = $derived(data.rhythm?.days?.length ?? 0);
	const hasHistory = $derived((data.sets?.totalCount ?? 0) > 0);
	// The tier-flow section stays hidden until there is a week of data.
	const showTierFlow = $derived(rhythmDayCount >= 7);
</script>

<main class="hub">
	<NextSetCard
		preview={data.nextSetPreview}
		active={data.activeSession}
		setNumber={setsToday + (data.activeSession?.active ? 0 : 1)}
	/>

	{#if hasHistory}
		<RhythmChart rhythm={data.rhythm} days={Math.min(28, Math.max(rhythmDayCount, 1))} />

		{#if showTierFlow}
			<TierFlow tierFlow={data.tierFlow} days={7} />
		{/if}

		<PassagesInRotation passages={data.passages} />
	{:else}
		<p class="first-set">{m.practiceHubFirstSet()}</p>
	{/if}
</main>

<style>
	.hub {
		--dim: color-mix(in srgb, var(--sub-color) 35%, var(--text-color));
		--rule: color-mix(in srgb, var(--sub-color) 25%, var(--bg-color));
		flex: 1 1 auto;
		min-width: 0;
		display: flex;
		flex-direction: column;
		gap: 2.25rem;
		max-width: 58rem;
		margin: 0 auto;
		padding: 2.75rem 2.25rem 3rem;
		background: var(--bg-color);
	}

	.first-set {
		margin: 0;
		font-family: var(--font-display);
		font-style: italic;
		font-size: 1rem;
		color: var(--sub-color);
	}

	@media (max-width: 700px) {
		.hub {
			gap: 1.5rem;
			padding: 1.25rem 1rem calc(120px + env(safe-area-inset-bottom, 0));
		}
	}
</style>
