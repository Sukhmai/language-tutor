<script lang="ts">
	import TextProgress from '$lib/TextProgress.svelte';
	import ComprehensionPanel from '$lib/ComprehensionPanel.svelte';
	import type { PageData } from './$types';

	let { data }: { data: PageData } = $props();
</script>

<svelte:head>
	<title>{data.thread.title || data.thread.preview || 'Study thread'}</title>
</svelte:head>

<main>
	<p class="eyebrow">{data.text.language.toUpperCase()} · material</p>
	<h1>{data.thread.title || data.thread.preview}</h1>
	<hr />
	<TextProgress textId={data.text.id} initialText={data.text} initialSavedSenses={data.savedSenses} />
	<ComprehensionPanel threadId={data.thread.id} initialSession={data.session} />
</main>

<style>
	main { flex: 1 1 auto; min-width: 0; max-width: 40rem; margin: 0 auto; padding: 4rem 1.5rem 6rem; }
	.eyebrow { margin: 0 0 .6rem; font-family: var(--font-mono); font-size: .7rem; letter-spacing: .12em; text-transform: uppercase; color: var(--sub-color); }
	h1 { margin: 0; font-family: var(--font-display); font-size: clamp(1.55rem, 3vw, 2.2rem); font-weight: 500; line-height: 1.15; }
	hr { margin: 1.6rem 0 2rem; border: none; border-top: 1px solid var(--sub-color); opacity: .35; }
</style>
