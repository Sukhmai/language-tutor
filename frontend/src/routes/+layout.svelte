<script lang="ts">
	import AccountPrompt from '$lib/AccountPrompt.svelte';
	import SaveProgressChooser from '$lib/SaveProgressChooser.svelte';
	import { toast } from '$lib/toast.svelte';
	import BrandLockup from '$lib/BrandLockup.svelte';
	import CourseMark from '$lib/CourseMark.svelte';
	import { groupThreads, pendingThreads } from '$lib/railGroups';
	import { railCollapse } from '$lib/railCollapse.svelte';
	import { nativeLanguageStore } from '$lib/nativeLanguage.svelte';
	import { transcriptMode } from '$lib/transcriptMode.svelte';
	import { languageEndonym } from '$lib/languages';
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
	import { onMount, tick } from 'svelte';
	import { mobile } from '$lib/mobile.svelte';
	import { readerUi } from '$lib/readerUi.svelte';
	import { acctPrompt } from '$lib/acctPrompt.svelte';
	import { capturePageview, identifyAnalyticsUser, initializeAnalytics } from '$lib/analytics';
	import '../app.css';

	let { data, children } = $props();

	const onSubmitRoute = $derived(page.url.pathname === '/submit');
	// The practice hub and video recaps mount their own ThreeColumnLayout,
	// while the video runner is full-bleed.
	const onPracticeRoute = $derived(page.url.pathname.startsWith('/practice'));
	// `/` is the bare home page: no rail, no study panel.
	const onHomeRoute = $derived(page.url.pathname === '/');
	// startsWith, not equality: /vocab/[id] carries its own rail and panel
	// too, and would otherwise inherit the global sidebar and StudyPanel
	// alongside them.
	const onVocabRoute = $derived(page.url.pathname.startsWith('/vocab'));
	const isAuthRoute = $derived(page.url.pathname.startsWith('/auth'));
	const isShareRoute = $derived(page.url.pathname.startsWith('/share/'));
	// `/read` renders the reader too (the latest thread, or the welcome lesson
	// before the visitor has a user), so it gets the reader's chrome.
	const isReaderRoute = $derived(
		page.url.pathname.startsWith('/thread/') || page.url.pathname.startsWith('/share/') || page.url.pathname === '/read'
	);
	// A shared lesson being previewed: shown as a temporary entry atop the list.
	const sharePreview = $derived<{ shareId: string; title: string } | null>(
		isShareRoute ? (page.data.sharePreview ?? null) : null
	);
	const mobileLabel = $derived(
		readerUi.eyebrowPending
			? m.railDetectingLanguage()
			: readerUi.eyebrowLang
				? `${readerUi.eyebrowLang.toUpperCase()} · material`
				: m.sidebarTitle()
	);
	// Word Storm is a full-screen game and the home page is a bare landing:
	// neither carries the Practice/Immerse/Vocab bottom bar.
	const showAppNav = $derived(
		!isAuthRoute && page.url.pathname !== '/' && page.url.pathname !== '/practice/storm'
	);

	// Run the sign-in nudge triggers off the layout data already loaded on
	// every navigation. acctPrompt decides whether anything actually shows.
	function evaluateAccountPrompt(isReturnVisit = false) {
		if (isShareRoute) return;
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
		if (page.url.pathname === '/read') return t.id === data.threads[0]?.id;
		return page.url.pathname === `/thread/${t.id}`;
	}

	// Centre the active row in the rail when the path changes, so a deep link or
	// an old text doesn't land on a rail showing nothing related. Keyed on the
	// path only: list refreshes and the learner's own scrolling never re-trigger
	// it. Desktop only -- the mobile drawer is a different scroller.
	let railScrollEl: HTMLElement | undefined = $state();
	$effect(() => {
		void page.url.pathname;
		const rail = railScrollEl;
		if (!rail || mobile.active) return;
		void tick().then(() => {
			const row = rail.querySelector<HTMLElement>('a.active');
			if (!row) return;
			const r = row.getBoundingClientRect();
			const v = rail.getBoundingClientRect();
			if (r.top >= v.top && r.bottom <= v.bottom) return;
			const reduce = window.matchMedia('(prefers-reduced-motion: reduce)').matches;
			rail.scrollTo({
				top: rail.scrollTop + (r.top - v.top) - (v.height - r.height) / 2,
				behavior: reduce ? 'auto' : 'smooth'
			});
		});
	});

	const groups = $derived(groupThreads(data.threads));
	const pending = $derived(pendingThreads(data.threads));

	// Detection finishes in the worker, possibly while the learner is on
	// another page, so keep the list fresh until nothing is pending.
	$effect(() => {
		if (pending.length === 0) return;
		const timer = setInterval(() => void invalidate('app:threads'), 4000);
		return () => clearInterval(timer);
	});

	// Server-side loads cannot see the browser's IANA timezone on a first
	// request. Persist it after hydration so later loads—and this one after
	// invalidation—define calendar days the same way the learner does.
	onMount(() => {
		mobile.start();
		railCollapse.start();
		nativeLanguageStore.start();
		transcriptMode.start();
		if (!isShareRoute) {
			initializeAnalytics(data.userId, data.hasAccount, getLocale());
			capturePageview(page.url);
		}

		const signedIn = page.url.searchParams.get('signedIn') === '1';
		const signedOut = page.url.searchParams.get('signedOut') === '1';
		if (signedIn || signedOut) {
			toast.show(signedIn ? m.acctPromptConfirmSaved() : m.acctPromptConfirmSignedOut());
			const clean = new URL(page.url);
			clean.searchParams.delete('signedIn');
			clean.searchParams.delete('signedOut');
			replaceState(clean, page.state);
		}

		const isReturnVisit = acctPrompt.touch();
		if (import.meta.env.DEV && page.url.searchParams.get('previewSavePrompt') === '1' && !data.hasAccount) {
			acctPrompt.reason = 'investment';
			acctPrompt.visible = true;
		} else {
			evaluateAccountPrompt(isReturnVisit);
		}

		const timezone = Intl.DateTimeFormat().resolvedOptions().timeZone;
		if (!timezone || document.cookie.includes(`timezone=${encodeURIComponent(timezone)}`)) return;

		document.cookie = `timezone=${encodeURIComponent(timezone)}; Path=/; Max-Age=31536000; SameSite=Lax`;
		void invalidate('app:reviewForecast');
	});

	// An anonymous visitor becomes a guest on their first action without a
	// navigation, so attach the new user to the running analytics session.
	$effect(() => {
		if (data.userId) identifyAnalyticsUser(data.userId, data.hasAccount, getLocale());
	});

	// Route changes park reader-specific transient state back at its baseline.
	afterNavigate(() => {
		readerUi.reset();
		if (!isShareRoute) {
			initializeAnalytics(data.userId, data.hasAccount, getLocale());
			capturePageview(page.url);
		}
		evaluateAccountPrompt();
	});
</script>

{#if isAuthRoute}
	{@render children()}
{:else}
	<!-- Practice and the vocabulary browser each own
	     their whole viewport and carry their own controls, so they render
	     bare -- no sidebar, no study panel. Everything else gets the three
	     column layout, with the panel holding every control that isn't
	     reading material. -->
	{#if onPracticeRoute || onVocabRoute || onHomeRoute}
		{@render children()}
	{:else}
		{#snippet threadList()}
			<div class="rail-head">
			<div class="rail-lockup">
				<BrandLockup size={20} wordmarkSize="1.125rem" gap="0.5rem" glyph="var(--sub-alt-color)" />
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
							<span class="preview">{m.newEntryLabel()}</span>
						</span>
						<span class="new-icon" aria-hidden="true">+</span>
					</a>
				</li>
			</ul>
			<hr class="rail-divider" />
			</div>
			<div class="rail-scroll" bind:this={railScrollEl}>
			<ul>
				{#each pending as t (t.id)}
					<li>
						<a href={threadHref(t)} class="pending-entry" class:active={threadActive(t)}>
							<span class="timestamp pending-tag">
								<span class="pending-dot" aria-hidden="true"></span>
								{m.railDetectingLanguage()}
							</span>
							<span class="preview">{preview(t.title || t.preview)}</span>
						</a>
					</li>
				{/each}
				{#if sharePreview}
					<li>
						<a href={`/share/${sharePreview.shareId}`} class="active preview-entry" aria-current="page">
							<span class="timestamp preview-tag">{m.sharePreviewTag()}</span>
							<span class="preview">{preview(sharePreview.title)}</span>
						</a>
					</li>
				{/if}
			</ul>
			<div class="groups">
				{#each groups as g (g.key)}
					{@const locked = g.threads.some(threadActive)}
					{@const open = locked || !railCollapse.isCollapsed(g.key)}
					<section class="group">
						<button
							type="button"
							class="group-head"
							class:locked
							aria-expanded={open}
							aria-controls={`rail-group-${g.key}`}
							onclick={() => {
								if (!locked) railCollapse.toggle(g.key);
							}}
						>
							{#if g.language}<CourseMark code={g.language} size={18} />{/if}
							<span class="group-name">
								{g.language ? languageEndonym(g.language) : m.railGettingStarted()}
							</span>
							<span class="group-count">{g.threads.length}</span>
							{#if !locked}
								<span class="group-chevron" class:open aria-hidden="true">⌄</span>
							{/if}
						</button>
						{#if open}
							<ul id={`rail-group-${g.key}`} class="group-body">
								{#each g.threads as t (t.id)}
									<li>
										<a href={threadHref(t)} class:active={threadActive(t)}>
											<span class="timestamp">{formatTimestamp(t.lastActivityAt)}</span>
											<span class="preview">{preview(t.title || t.preview)}</span>
										</a>
									</li>
								{/each}
							</ul>
						{/if}
					</section>
				{/each}
			</div>
			{#if data.threads.length === 0 && !sharePreview}
				<p class="status">{m.noTextsYet()}</p>
			{/if}
			</div>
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
	<SaveProgressChooser />

	<!-- HoverToken owns the mobile inspect semantic. Reader routes provide the
	     richer study sheet above; every other route gets this generic host. -->
	{#if mobile.active && !isReaderRoute && readerUi.inspectedToken}
		<TokenInspectorSheet />
	{/if}

	{#if toast.message}
		<p class="signed-in-toast" role="status">{toast.message}</p>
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
		border-radius: var(--radius-sm);
		background: var(--sub-alt-color);
		color: var(--main-color);
		font-family: var(--font-mono);
		font-size: var(--text-label-md);
		box-shadow: var(--elev-popover);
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
		font-family: var(--font-mono);
		font-size: var(--text-label-md);
		cursor: pointer;
	}

	.action-key-trigger::after {
		position: absolute;
		inset: -10px;
		content: '';
	}

	.action-key-trigger:focus-visible {
		outline: var(--focus-ring);
		outline-offset: var(--focus-offset);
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
		border-right: 1px solid var(--sub-color);
		background: var(--sub-alt-color);
		/* Pinned to the viewport like the practice rail: the head stays put
		   and only .rail-scroll scrolls. */
		display: flex;
		flex-direction: column;
		height: 100vh;
		overflow: hidden;
	}

	.rail-head {
		flex: 0 0 auto;
		padding: 2rem 1rem 0 1.5rem;
	}

	/* Fixed rule under the head; the first group's own top border would double it. */
	.rail-divider {
		margin: 0.75rem 0 0;
		opacity: 1;
		border-top-color: color-mix(in srgb, var(--sub-color) 35%, transparent);
	}

	.group:first-child {
		border-top: none;
	}

	.rail-scroll {
		flex: 1 1 auto;
		min-height: 0;
		overflow-y: auto;
		padding: 0 1rem 6rem 1.5rem;
	}

	/* The mobile drawer supplies its own padding and scroll. */
	@media (max-width: 700px) {
		.rail-head,
		.rail-scroll {
			padding: 0;
			overflow: visible;
		}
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
		border-radius: var(--radius-sm);
		border: 1px solid var(--sub-color);
		font-family: var(--font-mono);
		line-height: 1;
	}

	.new-entry:hover .new-icon,
	.new-entry.active .new-icon {
		color: var(--main-color);
		border-color: var(--main-color);
	}

	.pending-dot {
		display: inline-block;
		width: 0.4rem;
		height: 0.4rem;
		margin-right: 0.35rem;
		border-radius: 50%;
		background: currentColor;
		animation: pending-pulse 1.2s ease-in-out infinite;
	}

	@keyframes pending-pulse {
		50% {
			opacity: 0.25;
		}
	}

	@media (prefers-reduced-motion: reduce) {
		.pending-dot {
			animation: none;
		}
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
		border-radius: var(--radius-sm);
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
		font-size: var(--text-label-md);
		color: var(--sub-color);
	}

	.sidebar .preview-tag {
		letter-spacing: var(--tracking-label);
		text-transform: uppercase;
		font-size: var(--text-label-sm);
		color: var(--main-color);
	}

	.sidebar .preview {
		font-family: var(--font-body);
		font-size: var(--text-body-md);
		color: var(--text-color);
		overflow: hidden;
		text-overflow: ellipsis;
		white-space: nowrap;
	}

	.rail-lockup {
		margin-bottom: 1.25rem;
	}

	.groups {
		display: flex;
		flex-direction: column;
	}

	/* Pending / share-preview entries only take space when present. */
	.rail-scroll > ul:has(li) {
		margin: 0.5rem 0 0.25rem;
	}

	.group {
		padding: 0.625rem 0 0.75rem;
		border-top: 1px solid color-mix(in srgb, var(--sub-color) 35%, transparent);
	}

	.group-head {
		display: flex;
		align-items: center;
		gap: 0.5rem;
		width: 100%;
		padding: 0.375rem 0.6rem;
		border: none;
		border-radius: var(--radius-sm);
		background: none;
		color: var(--text-color);
		text-align: left;
		cursor: pointer;
	}

	.group-head:hover:not(.locked) {
		background: color-mix(in srgb, var(--bg-color) 32%, transparent);
	}

	.group-head.locked {
		cursor: default;
	}

	.group-head:focus-visible {
		outline: var(--focus-ring);
		outline-offset: var(--focus-offset);
	}

	.group-name {
		font-family: var(--font-display);
		font-style: italic;
		font-weight: 500;
		font-size: var(--text-body-md);
		line-height: 1.2;
	}

	.group-count {
		font-family: var(--font-mono);
		font-size: var(--text-label-sm);
		color: var(--sub-color);
	}

	.group-chevron {
		margin-left: auto;
		font-family: var(--font-mono);
		font-size: var(--text-label-sm);
		color: var(--sub-color);
		transition: transform 150ms ease;
	}

	.group-chevron.open {
		transform: rotate(180deg);
	}

	.group-body {
		margin-top: 0.25rem !important;
		display: flex;
		flex-direction: column;
		gap: 0.25rem;
	}

	.group-body li + li {
		margin-top: 0;
	}

	.eyebrow {
		margin: 0 0 0.75rem;
		font-family: var(--font-mono);
		font-size: var(--text-label-md);
		letter-spacing: var(--tracking-label);
		text-transform: uppercase;
		color: var(--sub-color);
	}

	hr {
		margin: 0 0 0.75rem;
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
