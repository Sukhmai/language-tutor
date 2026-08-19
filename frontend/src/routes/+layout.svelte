<script lang="ts">
	import favicon from '$lib/assets/favicon.svg';
	import ThemeSwitcher from '$lib/ThemeSwitcher.svelte';
	import SettingsMenu from '$lib/SettingsMenu.svelte';
	import PracticeTrigger from '$lib/PracticeTrigger.svelte';
	import AssessmentTrigger from '$lib/AssessmentTrigger.svelte';
	import VocabTrigger from '$lib/VocabTrigger.svelte';
	import { m } from '$lib/paraglide/messages.js';
	import { getLocale } from '$lib/paraglide/runtime.js';
	import { page } from '$app/state';
	import '../app.css';

	let { data, children } = $props();

	const selectedId = $derived(page.url.searchParams.get('id'));
	const onSubmitRoute = $derived(page.url.pathname === '/submit');
	const onPracticeRoute = $derived(page.url.pathname === '/practice');
	const onAssessmentRoute = $derived(page.url.pathname === '/assessment');
	const onVocabRoute = $derived(page.url.pathname === '/vocab');
	const isAuthRoute = $derived(
		page.url.pathname === '/login' || page.url.pathname.startsWith('/auth')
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

	function threadHref(t: { kind: string; id: string; textId: string }) {
		return t.kind === 'chat' ? `/chat/${t.id}` : `/?id=${t.textId}`;
	}

	function threadActive(t: { kind: string; id: string; textId: string }) {
		if (onSubmitRoute) return false;
		if (t.kind === 'chat') return page.url.pathname === `/chat/${t.id}`;
		return selectedId === t.textId;
	}
</script>

<svelte:head>
	<link rel="icon" href={favicon} />
</svelte:head>

{#if isAuthRoute}
	{@render children()}
{:else}
	<!-- Practice owns its whole viewport and carries its own header, so both
	     floating corners step on it: the trigger stack is a second way out
	     sitting on the passage, and the toolbar lands square on the header's
	     Exit link. Practice renders theme and language inline in that header
	     instead, where they can't collide. -->
	{#if !onPracticeRoute}
		<div class="top-left-triggers">
			<PracticeTrigger dueCount={data.dueCount} />
			<AssessmentTrigger />
			<VocabTrigger />
		</div>

		<div class="toolbar">
			<ThemeSwitcher />
			<SettingsMenu />
			{#if data.hasAccount}
				<form method="POST" action="/auth/logout">
					<button type="submit" class="sign-out">{m.signOut()}</button>
				</form>
			{:else}
				<a href="/auth/google" class="sign-in">{m.signInWithGoogle()}</a>
			{/if}
		</div>
	{/if}

	{#if onPracticeRoute || onAssessmentRoute || onVocabRoute}
		{@render children()}
	{:else}
		<div class="layout">
			<nav class="sidebar">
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
								<span class="preview">{preview(t.preview)}</span>
							</a>
						</li>
					{/each}
				</ul>
				{#if data.threads.length === 0}
					<p class="status">{m.noTextsYet()}</p>
				{/if}
			</nav>

			{@render children()}
		</div>
	{/if}
{/if}

<style>
	.toolbar {
		position: fixed;
		top: 1rem;
		right: 1rem;
		z-index: 20;
		display: flex;
		align-items: center;
		gap: 0.5rem;
	}

	.top-left-triggers {
		position: fixed;
		top: 1rem;
		left: 1rem;
		z-index: 20;
		display: flex;
		flex-direction: column;
		align-items: flex-start;
		gap: 0.5rem;
	}

	.layout {
		display: flex;
		align-items: flex-start;
		width: 100%;
		margin: 0 auto;
	}

	.sidebar {
		flex: 0 0 15%;
		min-width: 250px;
		position: sticky;
		top: 0;
		padding: 8rem 1rem 6rem 1.5rem;
		border-right: 1px solid var(--sub-color);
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

	.sign-out {
		font-family: var(--font-mono);
		font-size: 0.75rem;
		color: var(--sub-color);
		background: none;
		border: 1px solid var(--sub-color);
		border-radius: 0.25rem;
		padding: 0.3rem 0.6rem;
		cursor: pointer;
	}

	.sign-out:hover {
		color: var(--main-color);
		border-color: var(--main-color);
	}

	.sign-in {
		font-family: var(--font-mono);
		font-size: 0.75rem;
		color: var(--bg-color);
		background: var(--main-color);
		border: 1px solid var(--main-color);
		border-radius: 0.25rem;
		padding: 0.3rem 0.6rem;
		text-decoration: none;
	}

	.sign-in:hover {
		opacity: 0.85;
	}
</style>
