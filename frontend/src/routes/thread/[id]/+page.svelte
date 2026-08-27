<script lang="ts">
	import TextProgress from '$lib/TextProgress.svelte';
	import type { PageData } from './$types';

	let { data }: { data: PageData } = $props();

	function youtubeEmbedUrl(rawUrl: string): string | null {
		try {
			const url = new URL(rawUrl);
			const host = url.hostname.toLowerCase().replace(/^www\./, '');
			let videoId = '';

			if (host === 'youtu.be') {
				videoId = url.pathname.slice(1).split('/')[0] ?? '';
			} else if (host === 'youtube.com' || host === 'm.youtube.com') {
				videoId = url.searchParams.get('v') ?? '';
				if (!videoId) {
					for (const prefix of ['/shorts/', '/embed/', '/live/']) {
						if (url.pathname.startsWith(prefix)) {
							videoId = url.pathname.slice(prefix.length).split('/')[0] ?? '';
							break;
						}
					}
				}
			}

			if (!/^[A-Za-z0-9_-]{11}$/.test(videoId)) return null;
			return `https://www.youtube-nocookie.com/embed/${videoId}`;
		} catch {
			return null;
		}
	}

	const embedUrl = $derived(
		data.text.source === 'youtube' ? youtubeEmbedUrl(data.text.url) : null
	);
</script>

<svelte:head>
	<title>{data.thread.title || data.thread.preview || 'Study thread'}</title>
</svelte:head>

<main>
	{#if embedUrl}
		<div class="video-frame">
			<iframe
				src={embedUrl}
				title={data.thread.title || 'YouTube video'}
				allow="accelerometer; autoplay; clipboard-write; encrypted-media; gyroscope; picture-in-picture; web-share"
				allowfullscreen
			></iframe>
		</div>
	{/if}
	<p class="eyebrow">{data.text.language.toUpperCase()} · material</p>
	<h1>{data.thread.title || data.thread.preview}</h1>
	<hr />
	{#key data.thread.id}
		<TextProgress
			textId={data.text.id}
			initialText={data.text}
			initialSavedSenses={data.savedSenses}
			threadTitle={data.thread.title || data.thread.preview}
		/>
	{/key}
</main>

<style>
	/* position: relative is the containing block for the selection ribbon and
	   the Shadow / Ask column takeovers rendered inside TextProgress. */
	main { position: relative; flex: 1 1 auto; min-width: 0; max-width: 40rem; margin: 0 auto; padding: 4rem 1.5rem 6rem; }
	.video-frame { position: relative; aspect-ratio: 16 / 9; margin-bottom: 2rem; overflow: hidden; background: var(--sub-alt-color); }
	.video-frame iframe { display: block; width: 100%; height: 100%; border: 0; }
	.eyebrow { margin: 0 0 .6rem; font-family: var(--font-mono); font-size: .7rem; letter-spacing: .12em; text-transform: uppercase; color: var(--sub-color); }
	h1 { margin: 0; font-family: var(--font-display); font-size: clamp(1.55rem, 3vw, 2.2rem); font-weight: 500; line-height: 1.15; }
	hr { margin: 1.6rem 0 2rem; border: none; border-top: 1px solid var(--sub-color); opacity: .35; }
</style>
