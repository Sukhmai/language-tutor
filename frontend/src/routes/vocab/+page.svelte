<script lang="ts">
	import { onMount, untrack } from 'svelte';
	import { deserialize } from '$app/forms';
	import { m } from '$lib/paraglide/messages.js';
	import { readReturnTo } from '$lib/returnTo';
	import { getLocale } from '$lib/paraglide/runtime.js';
	import { ReviewMode, WordSort } from '$lib/gen/vocab/v1/vocab_pb';
	import type { UserWord } from '$lib/gen/vocab/v1/vocab_pb';
	import { statusColorVar, statusLabel } from '$lib/wordLabels';
	import WordCard from '$lib/WordCard.svelte';
	import type { PageData } from './$types';

	let { data }: { data: PageData } = $props();

	// Exit goes back to whatever the study panel recorded on the way in, so a
	// session launched from /?id=<text> returns to that text rather than the
	// default one. SSR has no sessionStorage, so this starts at '/' and is
	// corrected on hydration.
	let returnHref = $state('/');
	onMount(() => {
		returnHref = readReturnTo();
	});

	const STATUSES = ['new', 'learning', 'familiar', 'strong', 'known'] as const;

	const stats = $derived(data.stats);
	const markers = $derived(stats?.cefrMarkers ?? []);
	const maxMarkerWords = $derived(markers.length > 0 ? markers[markers.length - 1].wordCount : 0);
	const effectiveKnownWords = $derived(stats?.effectiveKnownWords ?? 0);
	const fillRatio = $derived(maxMarkerWords > 0 ? Math.min(effectiveKnownWords / maxMarkerWords, 1) : 0);

	let words = $state<UserWord[]>(untrack(() => data.words));
	let hasNextPage = $state(untrack(() => data.hasNextPage));
	let search = $state('');
	let selectedStatuses = $state<string[]>([]);
	let sort = $state(WordSort.UNSPECIFIED);
	let loading = $state(false);
	let errorMessage = $state('');
	let searchDebounce: ReturnType<typeof setTimeout> | undefined;
	let sentinelEl: HTMLDivElement | undefined = $state();

	const leftWords = $derived(words.filter((_, i) => i % 2 === 0));
	const rightWords = $derived(words.filter((_, i) => i % 2 === 1));

	$effect(() => {
		if (!sentinelEl) return;
		const observer = new IntersectionObserver(
			(entries) => {
				if (entries[0]?.isIntersecting) loadMore();
			},
			{ rootMargin: '400px' }
		);
		observer.observe(sentinelEl);
		return () => observer.disconnect();
	});

	const dateFormatter = new Intl.DateTimeFormat(getLocale(), {
		dateStyle: 'medium',
		timeStyle: 'short'
	});

	function toggleStatus(status: string) {
		selectedStatuses = selectedStatuses.includes(status)
			? selectedStatuses.filter((s) => s !== status)
			: [...selectedStatuses, status];
		runSearch();
	}

	function onSearchInput() {
		clearTimeout(searchDebounce);
		searchDebounce = setTimeout(runSearch, 300);
	}

	function onSortChange() {
		runSearch();
	}

	async function runSearch() {
		loading = true;
		errorMessage = '';
		const formData = new FormData();
		formData.set('search', search);
		formData.set('sort', String(sort));
		for (const status of selectedStatuses) formData.append('status', status);

		try {
			const response = await fetch('?/searchWords', { method: 'POST', body: formData });
			const result = deserialize(await response.text());
			if (result.type !== 'success') throw new Error('search failed');
			const payload = result.data as { words: UserWord[]; hasNextPage: boolean };
			words = payload.words;
			hasNextPage = payload.hasNextPage;
		} catch {
			errorMessage = m.vocabEmptyState();
		} finally {
			loading = false;
		}
	}

	// Cursor's meaning depends on the active sort -- see
	// ListUserWordsRequest.cursor_value's doc comment.
	function cursorValueFor(word: UserWord): string {
		if (sort === WordSort.MASTERY_ASC || sort === WordSort.MASTERY_DESC) {
			return String(word.masteryScore);
		}
		if (sort === WordSort.NEXT_REVIEW) {
			return word.nextReviewAt;
		}
		return word.createdAt;
	}

	function reviewTypeLabel(mode: ReviewMode): string {
		if (mode === ReviewMode.RECOGNITION) return m.vocabReviewTypeRecognition();
		if (mode === ReviewMode.TYPED_RECOGNITION) return m.vocabReviewTypeTypedRecognition();
		return m.vocabReviewTypeRecall();
	}

	async function loadMore() {
		const last = words[words.length - 1];
		if (!last || loading) return;
		loading = true;
		errorMessage = '';
		const formData = new FormData();
		formData.set('search', search);
		formData.set('sort', String(sort));
		for (const status of selectedStatuses) formData.append('status', status);
		formData.set('cursorValue', cursorValueFor(last));
		formData.set('cursorId', last.id);

		try {
			const response = await fetch('?/loadMoreWords', { method: 'POST', body: formData });
			const result = deserialize(await response.text());
			if (result.type !== 'success') throw new Error('load more failed');
			const payload = result.data as { words: UserWord[]; hasNextPage: boolean };
			words = [...words, ...payload.words];
			hasNextPage = payload.hasNextPage;
		} catch {
			errorMessage = m.vocabEmptyState();
		} finally {
			loading = false;
		}
	}
</script>

<svelte:head>
	<title>{m.vocabEyebrow()}</title>
</svelte:head>

<div class="stage">
	<!-- Same story as /assessment: the floating trigger stack was this page's
	     only exit before the study panel replaced it. -->
	<a href={returnHref} class="exit">{m.exitPracticeLabel()}</a>
	<p class="eyebrow">{m.vocabEyebrow()}</p>

	<section class="progress">
		<div class="progress-track">
			<div class="progress-fill" style={`width: ${fillRatio * 100}%`}></div>
			{#each markers as marker (marker.level)}
				<div
					class="progress-marker"
					style={`left: ${Math.min((marker.wordCount / maxMarkerWords) * 100, 100)}%`}
				>
					<span class="progress-marker-label">{marker.level}</span>
				</div>
			{/each}
		</div>
		<p class="progress-caption">
			{m.vocabEffectiveWordsLabel()}: {Math.round(effectiveKnownWords)}
			{#if stats?.hasAbility && stats.ability}
				&middot; {m.assessmentRecapRankLabel()}
				{m.assessmentRecapRangeNote({
					low: stats.ability.estimatedRankLow,
					high: stats.ability.estimatedRankHigh
				})}
			{/if}
		</p>
	</section>

	<section class="filters">
		<input
			type="search"
			class="search-input"
			placeholder={m.vocabSearchPlaceholder()}
			bind:value={search}
			oninput={onSearchInput}
		/>
		<div class="status-filters">
			{#each STATUSES as status (status)}
				<button
					type="button"
					class="status-filter"
					class:active={selectedStatuses.includes(status)}
					style={`--pill-color: var(${statusColorVar(status)})`}
					onclick={() => toggleStatus(status)}
				>
					{statusLabel(status)}
				</button>
			{/each}
		</div>
		<select class="sort-select" bind:value={sort} onchange={onSortChange}>
			<option value={WordSort.UNSPECIFIED}>{m.vocabSortRecency()}</option>
			<option value={WordSort.MASTERY_ASC}>{m.vocabSortMasteryAsc()}</option>
			<option value={WordSort.MASTERY_DESC}>{m.vocabSortMasteryDesc()}</option>
			<option value={WordSort.NEXT_REVIEW}>{m.vocabSortNextReview()}</option>
		</select>
	</section>

	{#if errorMessage}
		<p class="error">{errorMessage}</p>
	{/if}

	{#snippet wordRow(word: UserWord)}
		<li class="word-row">
			<div class="word-row-main">
				{#if word.translation}
					<p class="word-lemma">{word.lemma}</p>
				{/if}
				<WordCard
					lemma={word.lemma}
					translation={word.translation}
					altTranslations={word.altTranslations}
					frequencyRank={word.frequencyRank}
				/>
			</div>
			<div class="word-row-meta">
				<span
					class="status-pill"
					style={`--pill-color: var(${statusColorVar(word.status)})`}
				>
					{statusLabel(word.status)}
				</span>
				<div class="review-state" aria-label={m.vocabReviewStateLabel()}>
					<div class="review-schedule">
						<svg class="review-schedule-icon" viewBox="0 0 16 16" aria-hidden="true">
							<rect x="2.5" y="3.5" width="11" height="10" rx="1.5" />
							<path d="M5 2.5v2M11 2.5v2M2.5 6.5h11" />
						</svg>
						{#if word.nextReviewAt}
							<time datetime={word.nextReviewAt}>
								{dateFormatter.format(new Date(word.nextReviewAt))}
							</time>
						{:else}
							<span>{m.vocabNotScheduledLabel()}</span>
						{/if}
					</div>
					<span class="review-type">{reviewTypeLabel(word.nextReviewMode)}</span>
				</div>
			</div>
		</li>
	{/snippet}

	{#if words.length === 0 && !loading}
		<p class="empty-state">{m.vocabEmptyState()}</p>
	{:else}
		<div class="word-list">
			<ul class="word-column">
				{#each leftWords as word (word.id)}
					{@render wordRow(word)}
				{/each}
			</ul>
			<ul class="word-column">
				{#each rightWords as word (word.id)}
					{@render wordRow(word)}
				{/each}
			</ul>
		</div>

		{#if hasNextPage}
			<div bind:this={sentinelEl} class="load-sentinel"></div>
		{/if}
	{/if}
</div>

<style>
	.stage {
		position: relative;
		max-width: 52rem;
		margin: 0 auto;
		padding: 5.5rem 1.5rem 4rem;
		display: flex;
		flex-direction: column;
		gap: 1.5rem;
	}

	.eyebrow {
		margin: 0;
		font-family: var(--font-mono);
		font-size: 0.7rem;
		letter-spacing: 0.12em;
		text-transform: uppercase;
		color: var(--sub-color);
	}

	.progress {
		display: flex;
		flex-direction: column;
		gap: 0.5rem;
	}

	.progress-track {
		position: relative;
		height: 10px;
		border-radius: 999px;
		background: var(--sub-alt-color);
		border: 1px solid var(--sub-color);
		margin-top: 1.5rem;
	}

	.progress-fill {
		height: 100%;
		border-radius: 999px;
		background: var(--main-color);
		transition: width 300ms ease;
	}

	.progress-marker {
		position: absolute;
		top: 0;
		bottom: 0;
		width: 1px;
		background: var(--bg-color);
		transform: translateX(-50%);
	}

	.progress-marker-label {
		position: absolute;
		top: -1.3rem;
		left: 50%;
		transform: translateX(-50%);
		font-family: var(--font-mono);
		font-size: 0.6rem;
		letter-spacing: 0.04em;
		color: var(--sub-color);
		white-space: nowrap;
	}

	.progress-caption {
		margin: 0;
		font-family: var(--font-mono);
		font-size: 0.75rem;
		color: var(--sub-color);
	}

	.filters {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		gap: 0.75rem;
	}

	.search-input {
		flex: 1 1 12rem;
		font-family: var(--font-body);
		font-size: 0.9rem;
		color: var(--text-color);
		background: var(--sub-alt-color);
		border: 1px solid var(--sub-color);
		border-radius: 0.4rem;
		padding: 0.45rem 0.7rem;
	}

	.status-filters {
		display: flex;
		flex-wrap: wrap;
		gap: 0.4rem;
	}

	.status-filter {
		font-family: var(--font-mono);
		font-size: 0.65rem;
		letter-spacing: 0.04em;
		text-transform: uppercase;
		color: var(--pill-color);
		background: transparent;
		border: 1px solid color-mix(in srgb, var(--pill-color) 45%, transparent);
		border-radius: 999px;
		padding: 0.25rem 0.65rem;
		cursor: pointer;
	}

	.status-filter.active {
		background: color-mix(in srgb, var(--pill-color) 18%, transparent);
		border-color: var(--pill-color);
	}

	.sort-select {
		font-family: var(--font-mono);
		font-size: 0.75rem;
		color: var(--text-color);
		background: var(--sub-alt-color);
		border: 1px solid var(--sub-color);
		border-radius: 0.4rem;
		padding: 0.4rem 0.6rem;
	}

	.error {
		margin: 0;
		font-family: var(--font-body);
		font-size: 0.85rem;
		color: var(--error-color);
	}

	.empty-state {
		font-family: var(--font-display);
		font-style: italic;
		color: var(--sub-color);
	}

	.word-list {
		display: flex;
		gap: 0.75rem;
	}

	.word-column {
		list-style: none;
		margin: 0;
		padding: 0;
		flex: 1;
		min-width: 0;
		display: flex;
		flex-direction: column;
		gap: 0.75rem;
	}

	@media (max-width: 40rem) {
		.word-list {
			flex-direction: column;
		}
	}

	.word-row {
		display: flex;
		justify-content: space-between;
		gap: 1rem;
		background: var(--sub-alt-color);
		border: 1px solid var(--sub-color);
		border-radius: 0.5rem;
		padding: 0.75rem 1rem;
	}

	.word-row-main {
		flex: 1;
		min-width: 0;
	}

	.word-lemma {
		margin: 0 0 0.15rem;
		font-family: var(--font-mono);
		font-size: 0.7rem;
		letter-spacing: 0.03em;
		color: var(--sub-color);
	}

	.word-row-meta {
		flex-shrink: 0;
		display: flex;
		flex-direction: column;
		align-items: flex-end;
		gap: 0.35rem;
	}

	.status-pill {
		font-family: var(--font-mono);
		font-size: 0.65rem;
		letter-spacing: 0.06em;
		text-transform: uppercase;
		color: var(--pill-color);
		border: 1px solid var(--pill-color);
		border-radius: 999px;
		padding: 0.2rem 0.6rem;
		white-space: nowrap;
	}

	.review-state {
		display: flex;
		flex-direction: column;
		align-items: flex-end;
		gap: 0.4rem;
		border-left: 1px solid color-mix(in srgb, var(--sub-color) 55%, transparent);
		padding-left: 0.75rem;
	}

	.review-schedule {
		display: flex;
		align-items: center;
		gap: 0.35rem;
		font-family: var(--font-mono);
		font-size: 0.65rem;
		color: var(--sub-color);
		white-space: nowrap;
	}

	.review-schedule-icon {
		width: 0.8rem;
		height: 0.8rem;
		flex-shrink: 0;
		fill: none;
		stroke: var(--main-color);
		stroke-linecap: round;
		stroke-linejoin: round;
		stroke-width: 1.25;
	}

	.review-type {
		font-family: var(--font-mono);
		font-size: 0.65rem;
		color: var(--main-color);
		border: 1px solid color-mix(in srgb, var(--main-color) 50%, transparent);
		border-radius: 999px;
		padding: 0.15rem 0.45rem;
		white-space: nowrap;
	}

	@media (max-width: 28rem) {
		.word-row {
			align-items: flex-start;
		}

		.review-state {
			align-items: flex-start;
			border-top: 1px solid color-mix(in srgb, var(--sub-color) 55%, transparent);
			border-left: 0;
			padding-top: 0.55rem;
			padding-left: 0;
		}
	}

	.load-sentinel {
		height: 1px;
	}

	/* Exit returns to wherever the study panel was when this session was
	   launched, not a hardcoded '/'. */
	.exit {
		position: absolute;
		top: 1.25rem;
		right: 1.25rem;
		font-family: var(--font-mono);
		font-size: 0.75rem;
		letter-spacing: 0.04em;
		text-transform: uppercase;
		color: var(--sub-color);
		border: 1px solid var(--sub-color);
		border-radius: 4px;
		padding: 4px 9px;
		text-decoration: none;
	}

	.exit:hover {
		color: var(--error-color);
		border-color: var(--error-color);
	}
</style>
