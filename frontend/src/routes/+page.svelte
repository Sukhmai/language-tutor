<script lang="ts">
	import { invalidateAll } from '$app/navigation';
	import HoverToken from '$lib/HoverToken.svelte';
	import { buildSegments } from '$lib/segments';
	import { m } from '$lib/paraglide/messages.js';
	import { defaultInputLanguage } from '$lib/languages';
	import type { PageData } from './$types';

	let { data }: { data: PageData } = $props();

	// Shared across every HoverToken instance so saving/unsaving one
	// occurrence of a lemma updates every other occurrence in the passage
	// immediately, instead of only after a reload re-fetches savedWords.
	let savedLemmas: Record<string, string> = $state({});
	$effect(() => {
		savedLemmas = { ...data.savedWords };
	});

	const segments = $derived(data.text ? buildSegments(data.text.content, data.text.tokens) : []);
	const youtubeVideoId = $derived(
		data.text?.source === 'youtube' ? extractYoutubeVideoId(data.text.url) : null
	);

	function extractYoutubeVideoId(url: string): string | null {
		try {
			const parsed = new URL(url);
			if (parsed.hostname === 'youtu.be') return parsed.pathname.slice(1) || null;
			if (parsed.hostname.endsWith('youtube.com')) return parsed.searchParams.get('v');
			return null;
		} catch {
			return null;
		}
	}
	const analyzing = $derived(data.text !== null && data.text.tokens.length === 0);
	// analyzed_at is set well before translated_at (analysis is local/fast,
	// translation is a network LLM call) -- tokens/morphology/frequency
	// render immediately via `analyzing`, HoverToken falls back to the
	// lemma until translations backfill.
	const translating = $derived(data.text !== null && data.text.analyzedAt !== '' && data.text.translatedAt === '');

	const MAX_POLL_ATTEMPTS = 30; // caps polling if a translate job is lost (e.g. enqueue failure) rather than merely slow
	const POLL_INTERVAL_MS = 2000;

	$effect(() => {
		if (!analyzing && !translating) return;

		let attempts = 0;
		const id = setInterval(() => {
			attempts += 1;
			if (attempts > MAX_POLL_ATTEMPTS) {
				clearInterval(id);
				return;
			}
			invalidateAll();
		}, POLL_INTERVAL_MS);

		return () => clearInterval(id);
	});
</script>

<svelte:head>
	<title>{m.pageTitle()}</title>
</svelte:head>

<main>
	{#if youtubeVideoId}
		<div class="video-embed">
			<iframe
				src={`https://www.youtube.com/embed/${youtubeVideoId}`}
				title={m.annotationEyebrow()}
				frameborder="0"
				allow="accelerometer; autoplay; clipboard-write; encrypted-media; gyroscope; picture-in-picture; web-share"
				allowfullscreen
			></iframe>
		</div>
	{/if}

	<p class="eyebrow">
		{m.annotationEyebrow()} · {(data.text?.language ?? defaultInputLanguage).toUpperCase()}
	</p>
	<hr />

	{#if data.text === null}
		<p class="status">{m.noTextsYet()}</p>
	{:else if analyzing}
		<p class="status">{m.analyzingStatus()}</p>
	{:else}
		<p class="passage">
			{#each segments as segment, i (i)}
				{#if segment.type === 'token'}
					<HoverToken token={segment.token} textId={data.text.id} {savedLemmas} />
				{:else}
					{segment.text}
				{/if}
			{/each}
		</p>
	{/if}
</main>

<style>
	main {
		flex: 1 1 auto;
		min-width: 0;
		max-width: 40rem;
		margin: 0 auto;
		padding: 4rem 1.5rem 6rem;
	}

	.video-embed {
		position: relative;
		width: 100%;
		aspect-ratio: 16 / 9;
		margin: 0 0 2rem;
		border-radius: 6px;
		overflow: hidden;
		background: var(--sub-alt-color);
	}

	.video-embed iframe {
		position: absolute;
		inset: 0;
		width: 100%;
		height: 100%;
		border: none;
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
		font-size: 1rem;
		line-height: 1.85;
		color: var(--text-color);
		white-space: pre-wrap;
	}
</style>
