<script lang="ts">
	import { page } from '$app/state';
	import { m } from '$lib/paraglide/messages.js';
	import { APP_NAME } from '$lib/brand';
	import ThreeColumnLayout from '$lib/ThreeColumnLayout.svelte';
	import SetRail from '$lib/practice/SetRail.svelte';
	import PracticePanel from '$lib/practice/PracticePanel.svelte';
	import type { LayoutData } from './$types';

	let { data, children }: { data: LayoutData; children: import('svelte').Snippet } = $props();

	const selectedSessionId = $derived((page.params.sessionId ?? '') as string);
	const selectedTriviaRunId = $derived((page.params.runId ?? '') as string);
</script>

<svelte:head>
	<title>{m.practiceHubTitleTab()} · {APP_NAME}</title>
</svelte:head>

<ThreeColumnLayout
	mobileLabel={m.practiceHubEyebrow()}
	mobileMenuLabel={m.practiceHubMenuLabel()}
>
	{#snippet left()}
		<SetRail
			sets={data.sets}
			sort={data.sort}
			selectedSessionId={selectedSessionId}
			selectedTriviaRunId={selectedTriviaRunId}
			timezone={data.timezone}
			preview={data.nextSetPreview}
			active={data.activeSession}
			progress={data.progress}
			activeTrivia={data.activeTrivia}
			triviaRuns={data.triviaRuns}
			triviaPersonalBest={data.triviaPersonalBest}
		/>
	{/snippet}

	{@render children()}

	{#snippet right()}
		<PracticePanel hasAccount={data.hasAccount} />
	{/snippet}

</ThreeColumnLayout>
