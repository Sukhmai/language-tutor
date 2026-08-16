<script lang="ts">
	import HoverToken from '$lib/HoverToken.svelte';
	import { buildSegments } from '$lib/segments';
	import type { Text } from '$lib/gen/text/v1/text_pb';

	let { textId, initialContent }: { textId: string; initialContent: string } = $props();

	let text = $state<Text | null>(null);
	let savedLemmas: Record<string, string> = $state({});

	const analyzing = $derived(text === null || text.tokens.length === 0);
	const translating = $derived(text !== null && text.analyzedAt !== '' && text.translatedAt === '');
	const segments = $derived(text ? buildSegments(text.content, text.tokens) : []);

	const MAX_POLL_ATTEMPTS = 30;
	const POLL_INTERVAL_MS = 2000;

	async function poll() {
		const response = await fetch(`/submit/chat/text/${textId}`);
		if (!response.ok) return;
		const data = await response.json();
		text = data.text;
		savedLemmas = data.savedWords;
	}

	$effect(() => {
		poll();

		let attempts = 0;
		const id = setInterval(() => {
			attempts += 1;
			if (attempts > MAX_POLL_ATTEMPTS || (!analyzing && !translating)) {
				clearInterval(id);
				return;
			}
			poll();
		}, POLL_INTERVAL_MS);

		return () => clearInterval(id);
	});
</script>

<p class="reply">
	{#if analyzing}
		{initialContent}
	{:else}
		{#each segments as segment, i (i)}
			{#if segment.type === 'token'}
				<HoverToken token={segment.token} {textId} {savedLemmas} />
			{:else}
				{segment.text}
			{/if}
		{/each}
	{/if}
</p>

<style>
	.reply {
		margin: 0;
		font-family: var(--font-body);
		font-size: 1rem;
		line-height: 1.7;
		white-space: pre-wrap;
	}
</style>
