<script lang="ts">
	import TextProgress from '$lib/TextProgress.svelte';
	import { m } from '$lib/paraglide/messages.js';
	import { defaultInputLanguage } from '$lib/languages';
	import type { PageData } from './$types';

	let { data }: { data: PageData } = $props();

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
	{:else}
		{#key data.text.id}
			<TextProgress
				textId={data.text.id}
				initialText={data.text}
				initialSavedWords={data.savedWords}
			/>
		{/key}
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

</style>
