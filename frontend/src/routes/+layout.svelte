<script lang="ts">
	import favicon from '$lib/assets/favicon.svg';
	import BottomSheet from '$lib/BottomSheet.svelte';
	import MobilePracticeAction from '$lib/MobilePracticeAction.svelte';
	import StudyPanel from '$lib/StudyPanel.svelte';
	import ThreeColumnLayout from '$lib/ThreeColumnLayout.svelte';
	import { m } from '$lib/paraglide/messages.js';
	import { getLocale } from '$lib/paraglide/runtime.js';
	import { afterNavigate, invalidate } from '$app/navigation';
	import { page } from '$app/state';
	import { onMount } from 'svelte';
	import { mobile } from '$lib/mobile.svelte';
	import { readerUi } from '$lib/readerUi.svelte';
	import { selection } from '$lib/selection.svelte';
	import '../app.css';

	let { data, children } = $props();

	const onSubmitRoute = $derived(page.url.pathname === '/submit');
	const onPracticeRoute = $derived(page.url.pathname === '/practice');
	const onAssessmentRoute = $derived(page.url.pathname === '/assessment');
	// startsWith, not equality: /vocab/[id] carries its own rail and panel
	// too, and would otherwise inherit the global sidebar and StudyPanel
	// alongside them.
	const onVocabRoute = $derived(page.url.pathname.startsWith('/vocab'));
	const isAuthRoute = $derived(
		page.url.pathname === '/login' || page.url.pathname.startsWith('/auth')
	);
	const isReaderRoute = $derived(page.url.pathname.startsWith('/thread/'));
	const mobileLabel = $derived(
		readerUi.eyebrowLang ? `${readerUi.eyebrowLang.toUpperCase()} · material` : m.sidebarTitle()
	);
	const mobilePaused = $derived(
		readerUi.inspectedToken !== null || selection.range !== null
	);

	const timestampFormatter = $derived(
		new Intl.DateTimeFormat(getLocale(), { dateStyle: 'medium', timeStyle: 'short' })
	);

	function formatTimestamp(rfc3339: string) {
		return timestampFormatter.format(new Date(rfc3339));
	}

	function preview(content: string) {
		const singleLine = content.replace(/\s+/g, ' ').trim();
		return singleLine.length > 60 ? `${singleLine.slice(0, 60)}…` : singleLine;
	}

	function threadHref(t: { id: string }) {
		return `/thread/${t.id}`;
	}

	function threadActive(t: { id: string }) {
		if (onSubmitRoute) return false;
		return page.url.pathname === `/thread/${t.id}`;
	}

	// Server-side loads cannot see the browser's IANA timezone on a first
	// request. Persist it after hydration so later loads—and this one after
	// invalidation—define calendar days the same way the learner does.
	onMount(() => {
		mobile.start();

		const timezone = Intl.DateTimeFormat().resolvedOptions().timeZone;
		if (!timezone || document.cookie.includes(`timezone=${encodeURIComponent(timezone)}`)) return;

		document.cookie = `timezone=${encodeURIComponent(timezone)}; Path=/; Max-Age=31536000; SameSite=Lax`;
		void invalidate('app:reviewForecast');
	});

	// Route changes park reader-specific transient state back at its baseline.
	afterNavigate(() => readerUi.reset());
</script>

<svelte:head>
	<link rel="icon" href={favicon} />
</svelte:head>

{#if isAuthRoute}
	{@render children()}
{:else}
	<!-- Practice, the vocabulary check and the vocabulary browser each own
	     their whole viewport and carry their own controls, so they render
	     bare -- no sidebar, no study panel. Everything else gets the three
	     column layout, with the panel holding every control that isn't
	     reading material. -->
	{#if onPracticeRoute || onAssessmentRoute || onVocabRoute}
		{@render children()}
	{:else}
		{#snippet threadList()}
			<p class="eyebrow">{m.sidebarTitle()}</p>
			<hr />
			<ul>
				<li>
					<a
						href="/submit"
						class="new-entry"
						class:active={onSubmitRoute}
						aria-label={m.newTextLabel()}
					>
						<span class="entry-text">
							<span class="timestamp">{m.newEntryTimestamp()}</span>
							<span class="preview">{m.newEntryLabel()}</span>
						</span>
						<span class="new-icon" aria-hidden="true">+</span>
					</a>
				</li>
				{#each data.threads as t (t.id)}
					<li>
						<a href={threadHref(t)} class:active={threadActive(t)}>
							<span class="timestamp">{formatTimestamp(t.lastActivityAt)}</span>
							<span class="preview">{preview(t.title || t.preview)}</span>
						</a>
					</li>
				{/each}
			</ul>
			{#if data.threads.length === 0}
				<p class="status">{m.noTextsYet()}</p>
			{/if}
		{/snippet}

		<ThreeColumnLayout mobileLabel={mobileLabel} mobileMenuLabel={m.readerMenuLabel()}>
			{#snippet left()}
				<nav class="sidebar">
					{@render threadList()}
				</nav>
			{/snippet}

			{@render children()}

			{#snippet right()}
				<StudyPanel dueCount={data.dueCount} hasAccount={data.hasAccount} />
			{/snippet}

			{#snippet mobileAction()}
				<MobilePracticeAction dueCount={data.dueCount} paused={mobilePaused} />
			{/snippet}

			{#snippet mobilePanel()}
				<BottomSheet isReader={isReaderRoute} />
			{/snippet}
		</ThreeColumnLayout>
	{/if}
{/if}

<style>
	.sidebar {
		flex: 0 0 var(--left-rail-width);
		min-width: 0;
		position: sticky;
		top: 0;
		padding: 2rem 1rem 6rem 1.5rem;
		border-right: 1px solid var(--sub-color);
		background: var(--sub-alt-color);
		min-height: 100vh;
	}

	.new-entry {
		flex-direction: row !important;
		align-items: center;
		justify-content: space-between;
		gap: 0.5rem !important;
	}

	.entry-text {
		display: flex;
		flex-direction: column;
		gap: 0.15rem;
		min-width: 0;
	}

	.new-icon {
		flex-shrink: 0;
		display: flex;
		align-items: center;
		justify-content: center;
		width: 1.2rem;
		height: 1.2rem;
		border-radius: 4px;
		border: 1px solid var(--sub-color);
		font-family: var(--font-mono);
		line-height: 1;
	}

	.new-entry:hover .new-icon,
	.new-entry.active .new-icon {
		color: var(--main-color);
		border-color: var(--main-color);
	}

	.sidebar ul {
		list-style: none;
		margin: 0;
		padding: 0;
	}

	.sidebar li + li {
		margin-top: 0.5rem;
	}

	.sidebar a {
		display: flex;
		flex-direction: column;
		gap: 0.15rem;
		padding: 0.5rem 0.6rem;
		border-radius: 0.25rem;
		text-decoration: none;
		color: var(--text-color);
	}

	.sidebar a:hover {
		background: var(--sub-alt-color);
	}

	.sidebar a.active {
		background: var(--sub-alt-color);
		box-shadow: inset 2px 0 0 var(--main-color);
	}

	.sidebar .timestamp {
		font-family: var(--font-mono);
		font-size: 0.7rem;
		letter-spacing: 0.02em;
		color: var(--sub-color);
	}

	.sidebar .preview {
		font-family: var(--font-body);
		font-size: 0.9rem;
		color: var(--text-color);
		overflow: hidden;
		text-overflow: ellipsis;
		white-space: nowrap;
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
