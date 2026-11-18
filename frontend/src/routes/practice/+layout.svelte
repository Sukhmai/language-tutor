<script lang="ts">
	import { page } from '$app/state';
	import { m } from '$lib/paraglide/messages.js';
	import { APP_NAME } from '$lib/brand';
	import ThreeColumnLayout from '$lib/ThreeColumnLayout.svelte';
	import SetRail from '$lib/practice/SetRail.svelte';
	import PracticePanel from '$lib/practice/PracticePanel.svelte';
	import { isBarePracticePath } from '$lib/practice/videoSets';
	import type { LayoutData } from './$types';

	let { data, children }: { data: LayoutData; children: import('svelte').Snippet } = $props();

	const selectedSessionId = $derived((page.params.setId ?? '') as string);
</script>

<svelte:head>
	<title>{m.practiceHubTitleTab()} · {APP_NAME}</title>
</svelte:head>

{#if isBarePracticePath(page.url.pathname)}
	{@render children()}
{:else}
<ThreeColumnLayout
	mobileLabel={m.practiceHubEyebrow()}
	mobileMenuLabel={m.practiceHubMenuLabel()}
>
	{#snippet left()}
		<SetRail
			videoSets={data.videoSets}
			sort={data.sort}
			selectedSessionId={selectedSessionId}
			timezone={data.timezone}
			progress={data.progress}
			library={data.library}
		/>
	{/snippet}

	{@render children()}

	{#snippet right()}
		<PracticePanel hasAccount={data.hasAccount} />
	{/snippet}

</ThreeColumnLayout>
{/if}
