<script lang="ts">
	import { m } from '$lib/paraglide/messages.js';
	import ChatPanel from '$lib/ChatPanel.svelte';
	import type { PageData } from './$types';

	let { data }: { data: PageData } = $props();
</script>

<svelte:head>
	<title>{m.newTextEyebrow()}</title>
</svelte:head>

<main>
	{#key data.threadId}
		<ChatPanel threadId={data.threadId} initialMessages={data.messages} />
	{/key}
</main>

<style>
	main {
		flex: 1 1 auto;
		min-width: 0;
		max-width: 40rem;
		margin: 0 auto;
		padding: 4rem 1.5rem 6rem;
	}
</style>
