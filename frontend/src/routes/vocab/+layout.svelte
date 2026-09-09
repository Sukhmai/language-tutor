<script lang="ts">
	import { page } from '$app/state';
	import { m } from '$lib/paraglide/messages.js';
	import VocabRail from '$lib/VocabRail.svelte';
	import WordPanel from '$lib/WordPanel.svelte';
	import MobilePracticeAction from '$lib/MobilePracticeAction.svelte';
	import ThreeColumnLayout from '$lib/ThreeColumnLayout.svelte';
	import type { GetWordDetailResponse } from '$lib/gen/vocab/v1/vocab_pb';
	import type { LayoutData } from './$types';

	let { data, children }: { data: LayoutData; children: import('svelte').Snippet } = $props();

	// /vocab/[id] returns `detail`; /vocab does not. Read it off the merged
	// page data rather than threading it through a prop, so the layout does not
	// need to know which child route is mounted.
	const detail = $derived(page.data.detail as GetWordDetailResponse | undefined);
	const selectedWordId = $derived((page.params.id ?? '') as string);
</script>

<svelte:head>
	<title>{detail?.word ? `${detail.word.lemma} · ${m.vocabEyebrow()}` : m.vocabEyebrow()}</title>
</svelte:head>

<ThreeColumnLayout
	mobileLabel={m.vocabEyebrow()}
	mobileMenuLabel={m.vocabMenuLabel()}
	mobileRightLabel={detail?.word?.lemma ?? m.vocabEyebrow()}
>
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
			dueCount={data.dueCount}
			hasAccount={data.hasAccount}
		/>
	{/snippet}

	{#snippet mobileAction()}
		<MobilePracticeAction dueCount={data.dueCount} />
	{/snippet}
</ThreeColumnLayout>
