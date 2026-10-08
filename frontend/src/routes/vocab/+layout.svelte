<script lang="ts">
	import { afterNavigate } from '$app/navigation';
	import { page } from '$app/state';
	import { m } from '$lib/paraglide/messages.js';
	import { APP_NAME } from '$lib/brand';
	import BottomSheet from '$lib/BottomSheet.svelte';
	import VocabRail from '$lib/VocabRail.svelte';
	import WordPanel from '$lib/WordPanel.svelte';
	import ThreeColumnLayout from '$lib/ThreeColumnLayout.svelte';
	import type { SheetDetent } from '$lib/readerUi.svelte';
	import type { GetWordDetailResponse } from '$lib/gen/vocab/v1/vocab_pb';
	import type { LayoutData } from './$types';

	let { data, children }: { data: LayoutData; children: import('svelte').Snippet } = $props();

	// /vocab/[id] returns `detail`; /vocab does not. Read it off the merged
	// page data rather than threading it through a prop, so the layout does not
	// need to know which child route is mounted.
	const detail = $derived(page.data.detail as GetWordDetailResponse | undefined);
	const selectedWordId = $derived((page.params.id ?? '') as string);

	// The mobile word-detail sheet uses the shared BottomSheet engine. Detent is
	// plain local state here (no cross-component readers, unlike the reader's
	// readerUi-backed sheet). Opening a different word settles it back to peek.
	let sheetDetent = $state<SheetDetent>('peek');
	afterNavigate(() => {
		sheetDetent = 'peek';
	});
</script>

<svelte:head>
	<title
		>{detail?.word
			? `${detail.word.lemma} · ${m.vocabEyebrow()}`
			: m.vocabEyebrow()} · {APP_NAME}</title
	>
</svelte:head>

<ThreeColumnLayout mobileLabel={m.vocabEyebrow()} mobileMenuLabel={m.vocabMenuLabel()}>
	{#snippet left()}
		<VocabRail
			stats={data.stats}
			words={data.words}
			hasNextPage={data.hasNextPage}
			filters={data.filters}
			selectedWordId={decodeURIComponent(selectedWordId)}
			selectedWord={detail?.word}
		/>
	{/snippet}

	{@render children()}

	{#snippet right()}
		<WordPanel
			word={detail?.word}
			history={detail?.history ?? []}
			reviewCount={detail?.reviewCount ?? 0}
			correctCount={detail?.correctCount ?? 0}
			contextCount={detail?.contextCount ?? 0}
			tiers={detail?.tiers ?? []}
			hasAccount={data.hasAccount}
		/>
	{/snippet}

	{#snippet mobilePanel()}
		<!-- The sheet is the word detail; the /vocab index (no word) has no sheet. -->
		{#if detail?.word}
			<BottomSheet
				detent={sheetDetent}
				onDetent={(d) => (sheetDetent = d)}
				label={detail.word?.lemma ?? m.vocabEyebrow()}
			>
				{#snippet peek()}
					<p class="word-peek">{detail?.word?.lemma ?? m.vocabEyebrow()}</p>
				{/snippet}

				<WordPanel
					inSheet
					word={detail?.word}
					history={detail?.history ?? []}
					reviewCount={detail?.reviewCount ?? 0}
					correctCount={detail?.correctCount ?? 0}
					contextCount={detail?.contextCount ?? 0}
					tiers={detail?.tiers ?? []}
				/>
			</BottomSheet>
		{/if}
	{/snippet}
</ThreeColumnLayout>

<style>
	.word-peek {
		margin: 0;
		padding: 4px 16px 12px;
		font-family: var(--font-mono);
		font-size: var(--text-label-sm);
		letter-spacing: var(--tracking-label);
		text-transform: uppercase;
		color: var(--sub-color);
	}
</style>
