<script lang="ts">
	import ThreadReader from '$lib/ThreadReader.svelte';
	import { APP_NAME, SITE_URL } from '$lib/brand';
	import { languageDisplayName } from '$lib/languages';
	import { m } from '$lib/paraglide/messages.js';
	import { getLocale } from '$lib/paraglide/runtime.js';
	import type { PageData } from './$types';

	let { data }: { data: PageData } = $props();

	// Only the first-visit page speaks for the site. A signed-in learner at `/read`
	// is looking at their own thread, which keeps its own title.
	const language = $derived(languageDisplayName(data.reader.text.language, getLocale()));
	const title = $derived(`${m.homeTitle({ language })} · ${APP_NAME}`);
	const description = $derived(m.homeDescription());
</script>

<svelte:head>
	<!-- app.html deliberately has no og:title: a second one would win over this. -->
	<meta property="og:title" content={data.anonymous ? title : APP_NAME} />
	{#if data.anonymous}
		<meta name="description" content={description} />
		<link rel="canonical" href={`${SITE_URL}/read`} />
		<meta property="og:description" content={description} />
	{/if}
</svelte:head>

<ThreadReader data={data.reader} form={null} title={data.anonymous ? title : undefined} />
