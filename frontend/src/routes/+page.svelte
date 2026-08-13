<script lang="ts">
	import HoverToken from '$lib/HoverToken.svelte';
	import { buildSegments } from '$lib/segments';
	import type { PageData } from './$types';

	let { data }: { data: PageData } = $props();

	const segments = $derived(data.text ? buildSegments(data.text.content, data.text.tokens) : []);
	const analyzing = $derived(data.text !== null && data.text.tokens.length === 0);
</script>

<svelte:head>
	<title>Anotación</title>
</svelte:head>

<main>
	<p class="eyebrow">Anotación · ES</p>
	<hr />

	{#if data.text === null}
		<p class="status">No hay ningún texto todavía.</p>
	{:else if analyzing}
		<p class="status">Analizando…</p>
	{:else}
		<p class="passage">
			{#each segments as segment, i (i)}
				{#if segment.type === 'token'}
					<HoverToken token={segment.token} />
				{:else}
					{segment.text}
				{/if}
			{/each}
		</p>
	{/if}
</main>

<style>
	main {
		max-width: 40rem;
		margin: 0 auto;
		padding: 4rem 1.5rem 6rem;
	}

	.eyebrow {
		margin: 0 0 0.75rem;
		font-family: var(--font-mono);
		font-size: 0.7rem;
		letter-spacing: 0.12em;
		text-transform: uppercase;
		color: var(--sub-color);
	}

	hr {
		margin: 0 0 2.5rem;
		border: none;
		border-top: 1px solid var(--sub-color);
		opacity: 0.35;
	}

	.status {
		font-family: var(--font-display);
		font-style: italic;
		color: var(--sub-color);
	}

	.passage {
		font-family: var(--font-body);
		font-size: 1.35rem;
		line-height: 1.85;
		color: var(--text-color);
		white-space: pre-wrap;
	}
</style>
