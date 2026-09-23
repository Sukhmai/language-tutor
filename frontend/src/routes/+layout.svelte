<script lang="ts">
	import AccountPrompt from '$lib/AccountPrompt.svelte';
	import BrandLockup from '$lib/BrandLockup.svelte';
	import ActionKey from '$lib/ActionKey.svelte';
	import AppNav from '$lib/AppNav.svelte';
	import ReaderStudySheet from '$lib/ReaderStudySheet.svelte';
	import TokenInspectorSheet from '$lib/TokenInspectorSheet.svelte';
	import StudyPanel from '$lib/StudyPanel.svelte';
	import ThreeColumnLayout from '$lib/ThreeColumnLayout.svelte';
	import { m } from '$lib/paraglide/messages.js';
	import { getLocale } from '$lib/paraglide/runtime.js';
	import { afterNavigate, invalidate, replaceState } from '$app/navigation';
	import { page } from '$app/state';
	import { onMount } from 'svelte';
	import { mobile } from '$lib/mobile.svelte';
	import { readerUi } from '$lib/readerUi.svelte';
	import { acctPrompt } from '$lib/acctPrompt.svelte';
	import { capturePageview, initializeAnalytics } from '$lib/analytics';
	import '../app.css';

	let { data, children } = $props();

	const onSubmitRoute = $derived(page.url.pathname === '/submit');
	// startsWith, not equality: the practice hub (/practice, /practice/[id])
	// mounts its own ThreeColumnLayout the way /vocab does, and the card runner
	// (/practice/session) is full-bleed -- none of them want the global shell.
	const onPracticeRoute = $derived(page.url.pathname.startsWith('/practice'));
	const onAssessmentRoute = $derived(page.url.pathname === '/assessment');
	// startsWith, not equality: /vocab/[id] carries its own rail and panel
	// too, and would otherwise inherit the global sidebar and StudyPanel
	// alongside them.
	const onVocabRoute = $derived(page.url.pathname.startsWith('/vocab'));
	const isAuthRoute = $derived(page.url.pathname.startsWith('/auth'));
	const isReaderRoute = $derived(page.url.pathname.startsWith('/thread/'));
	const mobileLabel = $derived(
		readerUi.eyebrowLang ? `${readerUi.eyebrowLang.toUpperCase()} · material` : m.sidebarTitle()
	);
	const showAppNav = $derived(
		!isAuthRoute && !onAssessmentRoute && page.url.pathname !== '/practice/session' && page.url.pathname !== '/practice/trivia'
	);

	// One-off confirmation after the OAuth round trip / sign-out redirect.
	let authToast = $state<string | null>(null);

	// Run the sign-in nudge triggers off the layout data already loaded on
	// every navigation. acctPrompt decides whether anything actually shows.
	function evaluateAccountPrompt(isReturnVisit = false) {
		acctPrompt.maybeShow(
			{
				hasAccount: data.hasAccount,
				pathname: page.url.pathname,
				threadCount: data.threads.length,
				dueCount: data.dueCount
			},
			{ isReturnVisit }
		);
	}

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
		initializeAnalytics(data.userId, data.hasAccount, getLocale());
		capturePageview(page.url);

		const signedIn = page.url.searchParams.get('signedIn') === '1';
		const signedOut = page.url.searchParams.get('signedOut') === '1';
		if (signedIn || signedOut) {
			authToast = signedIn ? m.acctPromptConfirmSaved() : m.acctPromptConfirmSignedOut();
			const clean = new URL(page.url);
			clean.searchParams.delete('signedIn');
			clean.searchParams.delete('signedOut');
			replaceState(clean, page.state);
			setTimeout(() => (authToast = null), 4500);
		}

		evaluateAccountPrompt(acctPrompt.touch());

		const timezone = Intl.DateTimeFormat().resolvedOptions().timeZone;
		if (!timezone || document.cookie.includes(`timezone=${encodeURIComponent(timezone)}`)) return;

		document.cookie = `timezone=${encodeURIComponent(timezone)}; Path=/; Max-Age=31536000; SameSite=Lax`;
		void invalidate('app:reviewForecast');
	});

	// Route changes park reader-specific transient state back at its baseline.
	afterNavigate(() => {
		readerUi.reset();
		capturePageview(page.url);
		evaluateAccountPrompt();
	});
</script>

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
			<div class="rail-lockup">
				<BrandLockup
					size={20}
					wordmarkSize="1.125rem"
					gap="0.5rem"
					glyph="var(--sub-alt-color)"
				/>
			</div>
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

		<ThreeColumnLayout
			mobileLabel={mobileLabel}
			mobileMenuLabel={m.readerMenuLabel()}
			brandMark={!readerUi.eyebrowLang}
		>
			{#snippet left()}
				<nav class="sidebar">
					{@render threadList()}
				</nav>
			{/snippet}

			{@render children()}

			{#snippet right()}
				<StudyPanel hasAccount={data.hasAccount} />
			{/snippet}

			{#snippet mobileAux()}
				<!-- Summons the reader's gesture key as a popover under the bar;
				     the desktop left-margin card has no room on mobile. -->
				{#if isReaderRoute && readerUi.keyAvailable}
					<button
						type="button"
						class="action-key-trigger"
						aria-label={m.actionKeyExpandLabel()}
						aria-expanded={readerUi.actionKeyOpen}
						onclick={() => readerUi.toggleActionKey()}
					>
						?
					</button>
				{/if}
			{/snippet}

			{#snippet mobilePanel()}
				<!-- The study sheet belongs to the reader only; other routes
				     under this shell (e.g. /submit) get no bottom sheet. -->
				{#if isReaderRoute}
					<ReaderStudySheet />
					<ActionKey variant="popover" />
				{/if}
			{/snippet}
		</ThreeColumnLayout>
	{/if}
	{#if showAppNav}
		<AppNav variant="bottom" />
	{/if}

	<AccountPrompt />

	<!-- HoverToken owns the mobile inspect semantic. Reader routes provide the
	     richer study sheet above; every other route gets this generic host. -->
	{#if mobile.active && !isReaderRoute && readerUi.inspectedToken}
		<TokenInspectorSheet />
	{/if}

	{#if authToast}
		<p class="signed-in-toast" role="status">{authToast}</p>
	{/if}
{/if}

<style>
	/* One-off confirmation after returning from the OAuth round trip. */
	.signed-in-toast {
		position: fixed;
		left: 50%;
		bottom: 1.5rem;
		z-index: 46;
		margin: 0;
		padding: 0.55rem 1.1rem;
		border: 1px solid var(--main-color);
		border-radius: 999px;
		background: var(--sub-alt-color);
		color: var(--main-color);
		font-family: var(--font-mono);
		font-size: 0.7rem;
		letter-spacing: 0.03em;
		box-shadow: 0 10px 28px rgba(0, 0, 0, 0.16);
		transform: translateX(-50%);
	}

	@media (max-width: 700px) {
		.signed-in-toast {
			bottom: calc(var(--app-nav-mobile-height) + 0.75rem + env(safe-area-inset-bottom, 0));
		}
	}

	/* The gesture-key `?` in the mobile top bar. Mirrors ActionKey's own
	   collapsed toggle, sized to sit between the label and the action cluster. */
	.action-key-trigger {
		position: relative;
		flex: 0 0 auto;
		width: 24px;
		height: 24px;
		display: grid;
		place-items: center;
		padding: 0;
		border: 1px solid var(--sub-color);
		border-radius: 50%;
		background: var(--sub-alt-color);
		color: var(--sub-color);
		font: 11px var(--font-mono);
		cursor: pointer;
	}

	.action-key-trigger::after {
		position: absolute;
		inset: -10px;
		content: '';
	}

	.action-key-trigger:focus-visible {
		outline: 2px solid var(--main-color);
		outline-offset: 2px;
	}

	.action-key-trigger[aria-expanded='true'] {
		border-color: var(--main-color);
		color: var(--main-color);
	}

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

	.rail-lockup {
		margin-bottom: 1.25rem;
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
