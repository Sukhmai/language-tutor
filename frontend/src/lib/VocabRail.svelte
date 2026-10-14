<script lang="ts">
	import { tick, untrack } from 'svelte';
	import { goto } from '$app/navigation';
	import { page } from '$app/state';
	import BrandLockup from '$lib/BrandLockup.svelte';
	import LanguageFilter from '$lib/LanguageFilter.svelte';
	import { deserialize } from '$app/forms';
	import { getLocale } from '$lib/paraglide/runtime.js';
	import { m } from '$lib/paraglide/messages.js';
	import { WordSort } from '$lib/gen/vocab/v1/vocab_pb';
	import type { UserWord, VocabStats } from '$lib/gen/vocab/v1/vocab_pb';
	import { posLabel, statusColorVar, statusLabel } from '$lib/wordLabels';
	import { filtersToQuery, type VocabFilters } from '$lib/vocabFilters';
	import AnkiTransfer from '$lib/AnkiTransfer.svelte';
	import { studyLanguage } from '$lib/studyLanguage';

	let {
		stats,
		words: initialWords,
		hasNextPage: initialHasNextPage,
		filters,
		selectedWordId = '',
		selectedWord = undefined
	}: {
		stats: VocabStats | undefined;
		words: UserWord[];
		hasNextPage: boolean;
		filters: VocabFilters;
		selectedWordId?: string;
		selectedWord?: UserWord;
	} = $props();

	const TIERS = ['new', 'learning', 'familiar', 'strong', 'known'] as const;

	// An empty tier filter is the canonical URL representation of “all tiers”.
	// Keep that compact representation in the URL, but expose the effective
	// selection to the controls so the default state reads as selected.
	const effectiveTiers = $derived(filters.tiers.length === 0 ? TIERS : filters.tiers);

	function sortLabel(sort: WordSort): string {
		if (sort === WordSort.MASTERY_ASC) return m.vocabSortMasteryAsc();
		if (sort === WordSort.MASTERY_DESC) return m.vocabSortMasteryDesc();
		if (sort === WordSort.NEXT_REVIEW) return m.vocabSortNextReview();
		if (sort === WordSort.RECENTLY_UPDATED) return m.vocabSortRecentlyUpdated();
		return m.vocabSortRecency();
	}

	// The layout's load re-runs on every word navigation, which would discard
	// pages appended by loadMore. Keep the accumulated list keyed by the filter
	// signature and re-seed only when that signature actually changes -- not
	// merely because the URL's pathname moved to another word. The active
	// the study language is part of the signature: switching language leaves the filters
	// untouched but replaces the whole word set.
	const signature = $derived(
		`${studyLanguage()}|${filters.search}|${[...filters.tiers].sort().join(',')}|${filters.sort}`
	);
	// Seeded eagerly from the props rather than left to the effect below:
	// effects don't run during SSR, so a lazily-filled list would render the
	// rail empty on first paint and only populate on hydration.
	let loadedSignature = $state(untrack(() => signature));
	let words = $state<UserWord[]>(untrack(() => initialWords));
	let hasNextPage = $state(untrack(() => initialHasNextPage));
	let loading = $state(false);

	// Local echo of the search box so typing stays responsive while the
	// debounced navigation catches up.
	let searchText = $state(untrack(() => filters.search));

	$effect(() => {
		if (signature === loadedSignature) return;
		loadedSignature = signature;
		words = initialWords;
		hasNextPage = initialHasNextPage;
		// Re-sync the box from the URL too, so Back/Forward through a search
		// leaves the field showing the query that is actually applied.
		searchText = filters.search;
	});
	let searchDebounce: ReturnType<typeof setTimeout> | undefined;
	let searchEl: HTMLInputElement | undefined = $state();
	let sentinelEl: HTMLDivElement | undefined = $state();
	let listEl: HTMLElement | undefined = $state();
	let sortOpen = $state(false);
	let sortRoot: HTMLDivElement | undefined = $state();
	let sortTrigger: HTMLButtonElement | undefined = $state();

	const totalWords = $derived(
		Object.values(stats?.statusCounts ?? {}).reduce((sum, n) => sum + n, 0)
	);
	const filtersActive = $derived(filters.search !== '' || filters.tiers.length > 0);

	// The selected word may fall outside the filtered set. Rather than silently
	// deselecting it, pin it above the list under its own label so the centre
	// column and the rail never disagree about what is open.
	const selectionInList = $derived(words.some((w) => w.id === selectedWordId));
	const pinnedWord = $derived(
		selectedWord && selectedWordId !== '' && !selectionInList ? selectedWord : undefined
	);

	function rowMeta(word: UserWord): string {
		return posLabel(word.pos);
	}

	/** Rewrites the query string while staying on the current word. Selecting a
	 *  word never changes the filters, and filtering never changes the
	 *  selection. */
	function applyFilters(next: { search?: string; tiers?: string[]; sort?: WordSort }) {
		const query = filtersToQuery({
			search: next.search ?? filters.search,
			tiers: next.tiers ?? filters.tiers,
			sort: next.sort ?? filters.sort
		});
		goto(`${page.url.pathname}${query === '' ? '' : `?${query}`}`, {
			keepFocus: true,
			noScroll: true
		});
	}

	function toggleTier(tier: string) {
		// With no explicit tier filter, all tiers are effectively selected. The
		// first click should narrow to the clicked tier rather than exclude it.
		if (filters.tiers.length === 0) {
			applyFilters({ tiers: [tier] });
			return;
		}

		const nextTiers = filters.tiers.includes(tier)
			? filters.tiers.filter((t) => t !== tier)
			: [...filters.tiers, tier];
		// Selecting every tier is equivalent to having no tier filter, so return
		// to the canonical empty query state.
		applyFilters({
			tiers: nextTiers.length === TIERS.length ? [] : nextTiers
		});
	}

	function onSearchInput() {
		clearTimeout(searchDebounce);
		searchDebounce = setTimeout(() => applyFilters({ search: searchText }), 300);
	}

	function onSearchKeydown(event: KeyboardEvent) {
		if (event.key === 'Escape' && searchText !== '') {
			event.preventDefault();
			searchText = '';
			clearTimeout(searchDebounce);
			applyFilters({ search: '' });
		}
	}

	function closeSortMenu(restoreFocus = false) {
		sortOpen = false;
		if (restoreFocus) sortTrigger?.focus();
	}

	function sortOptionIndex(sort: WordSort): number {
		if (sort === WordSort.MASTERY_ASC) return 1;
		if (sort === WordSort.MASTERY_DESC) return 2;
		if (sort === WordSort.NEXT_REVIEW) return 3;
		if (sort === WordSort.RECENTLY_UPDATED) return 3;
		return 0;
	}

	function focusSortOption(index: number) {
		const options = sortRoot?.querySelectorAll<HTMLButtonElement>('[role="option"]');
		if (!options || options.length === 0) return;
		const normalizedIndex = (index + options.length) % options.length;
		options[normalizedIndex]?.focus();
	}

	async function openSortMenu(focusIndex?: number) {
		sortOpen = true;
		if (focusIndex !== undefined) {
			await tick();
			focusSortOption(focusIndex);
		}
	}

	function toggleSortMenu() {
		if (sortOpen) {
			closeSortMenu();
			return;
		}
		void openSortMenu();
	}

	function selectSort(sort: WordSort) {
		closeSortMenu(true);
		applyFilters({ sort });
	}

	function onSortTriggerKeydown(event: KeyboardEvent) {
		if (event.key === 'Escape' && sortOpen) {
			event.preventDefault();
			closeSortMenu(true);
			return;
		}
		if (event.key !== 'ArrowDown' && event.key !== 'ArrowUp' && event.key !== 'Enter' && event.key !== ' ') {
			return;
		}

		event.preventDefault();
		if (!sortOpen) {
			const current = sortOptionIndex(filters.sort);
			const step = event.key === 'ArrowUp' ? -1 : event.key === 'ArrowDown' ? 1 : 0;
			void openSortMenu(current + step);
		}
	}

	function onSortOptionKeydown(event: KeyboardEvent) {
		const options = Array.from(
			sortRoot?.querySelectorAll<HTMLButtonElement>('[role="option"]') ?? []
		);
		const current = options.indexOf(event.currentTarget as HTMLButtonElement);
		if (current === -1) return;

		if (event.key === 'ArrowDown' || event.key === 'ArrowUp') {
			event.preventDefault();
			const step = event.key === 'ArrowDown' ? 1 : -1;
			options[(current + step + options.length) % options.length]?.focus();
		} else if (event.key === 'Home' || event.key === 'End') {
			event.preventDefault();
			options[event.key === 'Home' ? 0 : options.length - 1]?.focus();
		} else if (event.key === 'Escape') {
			event.preventDefault();
			closeSortMenu(true);
		} else if (event.key === 'Enter' || event.key === ' ') {
			event.preventDefault();
			(event.currentTarget as HTMLButtonElement).click();
		}
	}

	function onWindowClick(event: MouseEvent) {
		if (sortOpen && sortRoot && !sortRoot.contains(event.target as Node)) closeSortMenu();
	}

	function onSortFocusout(event: FocusEvent) {
		const nextTarget = event.relatedTarget as Node | null;
		if (sortOpen && sortRoot && !sortRoot.contains(nextTarget)) closeSortMenu();
	}

	function clearFilters() {
		searchText = '';
		clearTimeout(searchDebounce);
		applyFilters({ search: '', tiers: [] });
	}

	// '/' focuses search, ↑/↓ step through the list. replaceState on the step,
	// so Back leaves the section rather than replaying every word walked past.
	function onWindowKeydown(event: KeyboardEvent) {
		const target = event.target as HTMLElement | null;
		if (event.key === 'Escape' && sortOpen) {
			event.preventDefault();
			closeSortMenu(true);
			return;
		}
		if (sortRoot?.contains(target)) return;
		const typing =
			target !== null && (target.tagName === 'INPUT' || target.tagName === 'TEXTAREA');

		if (event.key === '/' && !typing) {
			event.preventDefault();
			searchEl?.focus();
			return;
		}
		if (typing || (event.key !== 'ArrowDown' && event.key !== 'ArrowUp')) return;
		if (words.length === 0) return;

		event.preventDefault();
		const current = words.findIndex((w) => w.id === selectedWordId);
		const step = event.key === 'ArrowDown' ? 1 : -1;
		// From no selection, ↓ opens the first word and ↑ the last.
		const nextIndex =
			current === -1
				? step === 1
					? 0
					: words.length - 1
				: Math.min(Math.max(current + step, 0), words.length - 1);
		const next = words[nextIndex];
		if (!next || next.id === selectedWordId) return;
		goto(`/vocab/${encodeURIComponent(next.id)}${page.url.search}`, {
			replaceState: true,
			noScroll: true,
			keepFocus: true
		});
	}

	// Cursor's meaning depends on the active sort -- see
	// ListUserWordsRequest.cursor_value's doc comment.
	function cursorValueFor(word: UserWord): string {
		if (filters.sort === WordSort.MASTERY_ASC || filters.sort === WordSort.MASTERY_DESC) {
			return String(word.masteryScore);
		}
		if (filters.sort === WordSort.NEXT_REVIEW) return word.nextReviewAt;
		return word.createdAt;
	}

	async function loadMore() {
		const last = words[words.length - 1];
		if (!last || loading || !hasNextPage) return;
		loading = true;

		const formData = new FormData();
		formData.set('search', filters.search);
		formData.set('sort', String(filters.sort));
		for (const tier of filters.tiers) formData.append('status', tier);
		formData.set('cursorValue', cursorValueFor(last));
		formData.set('cursorId', last.id);

		try {
			const response = await fetch('/vocab?/loadMoreWords', { method: 'POST', body: formData });
			const result = deserialize(await response.text());
			if (result.type !== 'success') throw new Error('load more failed');
			const payload = result.data as { words: UserWord[]; hasNextPage: boolean };
			words = [...words, ...payload.words];
			hasNextPage = payload.hasNextPage;
		} catch {
			// A failed page just stops the infinite scroll; the words already
			// listed stay usable, so there is nothing to surface here.
			hasNextPage = false;
		} finally {
			loading = false;
		}
	}

	$effect(() => {
		if (!sentinelEl || !listEl) return;
		const observer = new IntersectionObserver(
			(entries) => {
				if (entries[0]?.isIntersecting) loadMore();
			},
			{ root: listEl, rootMargin: '400px' }
		);
		observer.observe(sentinelEl);
		return () => observer.disconnect();
	});

	const filterSummary = $derived.by(() => {
		if (!filtersActive) return sortLabel(filters.sort);
		const parts = filters.tiers.map((t) => statusLabel(t));
		if (filters.search !== '') parts.push(`“${filters.search}”`);
		return parts.join(', ');
	});
</script>

<svelte:window onkeydown={onWindowKeydown} onclick={onWindowClick} />

<nav class="rail" aria-label={m.vocabLabel()}>
	<!-- Same lockup as the texts rail. -->
	<div class="lockup">
		<BrandLockup size={20} wordmarkSize="1.125rem" gap="0.5rem" glyph="var(--sub-alt-color)" />
	</div>
	<div class="head">
		<div class="title-line">
			<span class="eyebrow">{m.vocabEyebrow()}</span>
			<span class="total">{totalWords.toLocaleString(getLocale())}</span>
		</div>

		<div class="search">
			<svg viewBox="0 0 16 16" aria-hidden="true">
				<circle cx="7" cy="7" r="4.2" fill="none" stroke="currentColor" stroke-width="1.3" />
				<path d="M10.2 10.2 L13.5 13.5" stroke="currentColor" stroke-width="1.3" stroke-linecap="round" />
			</svg>
			<input
				bind:this={searchEl}
				bind:value={searchText}
				type="search"
				placeholder={m.vocabSearchPlaceholder()}
				aria-label={m.vocabSearchPlaceholder()}
				oninput={onSearchInput}
				onkeydown={onSearchKeydown}
			/>
		</div>

		<div class="facets">
			{#each TIERS as tier (tier)}
				{@const selected = effectiveTiers.includes(tier)}
				<button
					type="button"
					class="facet"
					class:selected
					role="checkbox"
					aria-checked={selected}
					aria-label={m.vocabTierFilterLabel({ tier: statusLabel(tier) })}
					style={`--tier-color: var(${statusColorVar(tier)})`}
					onclick={() => toggleTier(tier)}
				>
					<span class="bar" aria-hidden="true"></span>
					<span class="name">{statusLabel(tier)}</span>
					<span class="count">{stats?.statusCounts?.[tier] ?? 0}</span>
				</button>
			{/each}
		</div>

		<LanguageFilter compact />

		<div class="control-line">
			<AnkiTransfer />
			<div class="sort" bind:this={sortRoot} onfocusout={onSortFocusout}>
				<button
					bind:this={sortTrigger}
					type="button"
					class="sort-trigger"
					aria-haspopup="listbox"
					aria-expanded={sortOpen}
					aria-controls="vocab-sort-options"
					aria-label={sortLabel(filters.sort)}
					onclick={toggleSortMenu}
					onkeydown={onSortTriggerKeydown}
				>
					<span>{sortLabel(filters.sort)}</span>
					<svg class:open={sortOpen} viewBox="0 0 10 6" aria-hidden="true">
						<path d="m1 1 4 4 4-4" fill="none" stroke="currentColor" stroke-linecap="round" stroke-linejoin="round" />
					</svg>
				</button>
				{#if sortOpen}
					<ul
						id="vocab-sort-options"
						class="sort-menu"
						role="listbox"
						aria-label={sortLabel(filters.sort)}
					>
						<li>
							<button
								type="button"
								class="sort-option"
								class:active={filters.sort === WordSort.UNSPECIFIED}
								role="option"
								aria-selected={filters.sort === WordSort.UNSPECIFIED}
								onclick={() => selectSort(WordSort.UNSPECIFIED)}
								onkeydown={onSortOptionKeydown}
							>
								{m.vocabSortRecency()}
							</button>
						</li>
						<li>
							<button
								type="button"
								class="sort-option"
								class:active={filters.sort === WordSort.MASTERY_ASC}
								role="option"
								aria-selected={filters.sort === WordSort.MASTERY_ASC}
								onclick={() => selectSort(WordSort.MASTERY_ASC)}
								onkeydown={onSortOptionKeydown}
							>
								{m.vocabSortMasteryAsc()}
							</button>
						</li>
						<li>
							<button
								type="button"
								class="sort-option"
								class:active={filters.sort === WordSort.MASTERY_DESC}
								role="option"
								aria-selected={filters.sort === WordSort.MASTERY_DESC}
								onclick={() => selectSort(WordSort.MASTERY_DESC)}
								onkeydown={onSortOptionKeydown}
							>
								{m.vocabSortMasteryDesc()}
							</button>
						</li>
						<li>
							<button
								type="button"
								class="sort-option"
								class:active={filters.sort === WordSort.RECENTLY_UPDATED}
								role="option"
								aria-selected={filters.sort === WordSort.RECENTLY_UPDATED}
								onclick={() => selectSort(WordSort.RECENTLY_UPDATED)}
								onkeydown={onSortOptionKeydown}
							>
								{m.vocabSortRecentlyUpdated()}
							</button>
						</li>
					</ul>
				{/if}
			</div>
		</div>
	</div>

	<div class="result-line">
		<span class="summary">{filterSummary}</span>
	</div>

	<div class="list" bind:this={listEl}>
		{#if pinnedWord}
			<p class="pinned-label">{m.vocabSelectedLabel()}</p>
			<a
				class="row selected"
				href={`/vocab/${encodeURIComponent(pinnedWord.id)}${page.url.search}`}
				style={`--tier-color: var(${statusColorVar(pinnedWord.status)})`}
				aria-current="page"
			>
				<span class="row-text">
					<span class="lemma">{pinnedWord.lemma}</span>
					<span class="visually-hidden">{statusLabel(pinnedWord.status)}</span>
					<span class="meta">{rowMeta(pinnedWord)}</span>
				</span>
				<span class="accent" aria-hidden="true"></span>
			</a>
			<hr />
		{/if}

		{#each words as word (word.id)}
			{@const isSelected = word.id === selectedWordId}
			<a
				class="row"
				class:selected={isSelected}
				href={`/vocab/${encodeURIComponent(word.id)}${page.url.search}`}
				style={`--tier-color: var(${statusColorVar(word.status)})`}
				aria-current={isSelected ? 'page' : undefined}
			>
				<span class="row-text">
					<span class="lemma">{word.lemma}</span>
					<span class="visually-hidden">{statusLabel(word.status)}</span>
					<span class="meta">{rowMeta(word)}</span>
				</span>
				<span class="accent" aria-hidden="true"></span>
			</a>
		{/each}

		{#if words.length === 0}
			<p class="empty">{m.vocabEmptyState()}</p>
			{#if filtersActive}
				<button type="button" class="clear" onclick={clearFilters}>{m.vocabClearFilters()}</button>
			{/if}
		{/if}

		{#if hasNextPage}
			<div class="sentinel" bind:this={sentinelEl}></div>
		{/if}
	</div>
</nav>

<style>
	.rail {
		position: sticky;
		top: 0;
		display: flex;
		height: 100vh;
		flex: 0 0 var(--left-rail-width);
		flex-direction: column;
		border-right: 1px solid var(--sub-color);
		background: var(--sub-alt-color);
		min-width: 0;
		overflow: hidden;
	}

	/* Region 1: fixed. Stays put while the list scrolls, so the filters are
	   still reachable at word 900. */
	.lockup {
		flex: 0 0 auto;
		padding: 1.375rem 1.125rem 0.25rem 1.5rem;
	}

	.head {
		display: flex;
		flex-direction: column;
		flex: 0 0 auto;
		gap: 0.75rem;
		padding: 1.375rem 1.125rem 0.75rem;
		border-bottom: 1px solid color-mix(in srgb, var(--sub-color) 30%, transparent);
	}

	.title-line {
		display: flex;
		align-items: baseline;
		justify-content: space-between;
	}

	.eyebrow {
		font-family: var(--font-mono);
		font-size: var(--text-label-md);
		letter-spacing: var(--tracking-label);
		text-transform: uppercase;
		color: var(--sub-color);
	}

	.total {
		font-family: var(--font-mono);
		font-size: var(--text-label-sm);
		color: color-mix(in srgb, var(--sub-color) 70%, var(--bg-color));
	}

	.search {
		display: flex;
		align-items: center;
		gap: 0.5rem;
		padding: 0.4375rem 0.625rem;
		border: 1px solid color-mix(in srgb, var(--sub-color) 35%, transparent);
		border-radius: var(--radius-sm);
		background: var(--bg-color);
		color: color-mix(in srgb, var(--sub-color) 70%, var(--bg-color));
	}

	.search svg {
		width: 12px;
		height: 12px;
		flex: 0 0 auto;
	}

	.search input {
		width: 100%;
		border: none;
		background: none;
		color: var(--text-color);
		font-family: var(--font-body);
		font-size: var(--text-body-sm);
	}

	.search input:focus {
		outline: none;
	}

	.search:focus-within {
		border-color: color-mix(in srgb, var(--main-color) 60%, transparent);
	}

	.facets {
		display: flex;
		flex-direction: column;
		gap: 1px;
	}

	.facet {
		display: flex;
		align-items: center;
		gap: 0.5625rem;
		padding: 0.375rem 0.5rem;
		border: none;
		border-radius: var(--radius-sm);
		background: none;
		font-family: var(--font-mono);
		font-size: var(--text-label-sm);
		letter-spacing: var(--tracking-label);
		text-transform: uppercase;
		text-align: left;
		cursor: pointer;
	}

	.facet .bar {
		width: 3px;
		height: 14px;
		flex: 0 0 auto;
		border-radius: var(--radius-xs);
		background: var(--tier-color);
		opacity: 0.55;
	}

	.facet .name {
		flex: 1 1 auto;
		color: color-mix(in srgb, var(--sub-color) 70%, var(--bg-color));
	}

	.facet .count {
		color: color-mix(in srgb, var(--sub-color) 55%, var(--bg-color));
	}

	.facet:hover .name {
		color: var(--text-color);
	}

	.facet.selected {
		background: color-mix(in srgb, var(--tier-color) 14%, transparent);
	}

	.facet.selected .bar {
		opacity: 1;
	}

	.facet.selected .name,
	.facet.selected .count {
		color: var(--tier-color);
	}

	.control-line {
		display: flex;
		align-items: center;
		justify-content: space-between;
		padding-top: 0.625rem;
		border-top: 1px solid color-mix(in srgb, var(--sub-color) 22%, transparent);
	}

	.sort {
		position: relative;
		max-width: 100%;
		font-family: var(--font-mono);
		font-size: var(--text-label-sm);
		letter-spacing: var(--tracking-label);
		text-transform: uppercase;
	}

	.sort-trigger {
		display: flex;
		align-items: center;
		gap: 0.375rem;
		max-width: 100%;
		padding: 0.25rem 0.375rem 0.25rem 0.5rem;
		border: 1px solid transparent;
		border-radius: var(--radius-sm);
		background: none;
		color: color-mix(in srgb, var(--sub-color) 70%, var(--bg-color));
		font: inherit;
		letter-spacing: inherit;
		text-transform: inherit;
		cursor: pointer;
	}

	.sort-trigger span {
		overflow: hidden;
		text-overflow: ellipsis;
		white-space: nowrap;
	}

	.sort-trigger svg {
		width: 9px;
		height: 6px;
		flex: 0 0 auto;
		transition: transform 150ms ease;
	}

	.sort-trigger svg.open {
		transform: rotate(180deg);
	}

	.sort-trigger:hover,
	.sort-trigger:focus-visible {
		border-color: color-mix(in srgb, var(--main-color) 45%, transparent);
		background: color-mix(in srgb, var(--main-color) 10%, transparent);
		color: var(--main-color);
	}

	.sort-trigger:focus-visible,
	.sort-option:focus-visible {
		outline: var(--focus-ring);
		outline-offset: var(--focus-offset);
	}

	.sort-menu {
		position: absolute;
		z-index: 2;
		top: calc(100% + 0.375rem);
		right: 0;
		min-width: max(100%, 11rem);
		margin: 0;
		padding: 0.25rem;
		border: 1px solid color-mix(in srgb, var(--sub-color) 55%, transparent);
		border-radius: var(--radius-sm);
		background: var(--sub-alt-color);
		box-shadow: var(--elev-popover);
		list-style: none;
	}

	.sort-option {
		display: block;
		width: 100%;
		padding: 0.4rem 0.5rem;
		border: none;
		border-radius: var(--radius-xs);
		background: none;
		color: color-mix(in srgb, var(--sub-color) 75%, var(--bg-color));
		font: inherit;
		letter-spacing: inherit;
		text-align: left;
		text-transform: inherit;
		white-space: nowrap;
		cursor: pointer;
	}

	.sort-option:hover,
	.sort-option:focus-visible,
	.sort-option.active {
		background: color-mix(in srgb, var(--main-color) 16%, transparent);
		color: var(--main-color);
	}

	/* Region 2: fixed. The one place the filtered state is stated in words --
	   cheap, and it makes an empty list explicable. */
	.result-line {
		display: flex;
		align-items: center;
		justify-content: space-between;
		flex: 0 0 auto;
		gap: 0.5rem;
		padding: 0.5625rem 1.125rem;
		border-bottom: 1px solid color-mix(in srgb, var(--sub-color) 16%, transparent);
		font-family: var(--font-mono);
		font-size: var(--text-label-sm);
		letter-spacing: var(--tracking-label);
		text-transform: uppercase;
		color: color-mix(in srgb, var(--sub-color) 70%, var(--bg-color));
	}

	.result-line .summary {
		overflow: hidden;
		text-overflow: ellipsis;
		white-space: nowrap;
	}

	/* The rail owns scrolling while the controls stay in place. */
	.list {
		display: flex;
		flex: 1 1 auto;
		flex-direction: column;
		gap: 2px;
		min-height: 0;
		overflow-y: auto;
		padding: 0.5rem 0.75rem;
	}

	.row {
		display: flex;
		align-items: center;
		justify-content: space-between;
		gap: 0.5rem;
		padding: 0.5rem 0.625rem;
		border-radius: var(--radius-sm);
		background: color-mix(in srgb, var(--tier-color) 6%, transparent);
		text-decoration: none;
	}

	.row-text {
		display: flex;
		min-width: 0;
		flex-direction: column;
		gap: 2px;
	}

	.row .lemma {
		overflow: hidden;
		font-family: var(--font-body);
		font-size: var(--text-body-md);
		color: var(--text-color);
		text-overflow: ellipsis;
		white-space: nowrap;
	}

	.row .meta {
		font-family: var(--font-mono);
		font-size: var(--text-label-sm);
		letter-spacing: var(--tracking-label);
		text-transform: uppercase;
		color: color-mix(in srgb, var(--sub-color) 70%, var(--bg-color));
	}

	.row .accent {
		align-self: stretch;
		width: 6px;
		min-height: 2rem;
		flex: 0 0 auto;
		border-radius: var(--radius-xs);
		background: var(--tier-color);
		opacity: 1;
	}

	.row:hover {
		background: color-mix(in srgb, var(--tier-color) 10%, transparent);
	}

	/* The same active treatment the sidebar's thread list uses. */
	.row.selected {
		background: color-mix(in srgb, var(--tier-color) 9%, var(--sub-alt-color));
		box-shadow: inset 2px 0 0 var(--main-color);
	}

	.row.selected .lemma {
		color: var(--main-color);
	}

	.row.selected .meta {
		color: var(--tier-color);
	}

	.row.selected .accent {
		opacity: 1;
	}

	.pinned-label {
		margin: 0.25rem 0.625rem 0.25rem;
		font-family: var(--font-mono);
		font-size: var(--text-label-sm);
		letter-spacing: var(--tracking-label);
		text-transform: uppercase;
		color: color-mix(in srgb, var(--sub-color) 60%, var(--bg-color));
	}

	.list hr {
		width: 100%;
		margin: 0.5rem 0;
		border: none;
		border-top: 1px solid color-mix(in srgb, var(--sub-color) 20%, transparent);
	}

	.empty {
		margin: 1rem 0.625rem 0.5rem;
		font-family: var(--font-display);
		font-style: italic;
		font-size: var(--text-body-md);
		color: var(--sub-color);
	}

	.clear {
		align-self: flex-start;
		margin-left: 0.625rem;
		padding: 0;
		border: none;
		background: none;
		color: var(--main-color);
		font-family: var(--font-mono);
		font-size: var(--text-label-sm);
		letter-spacing: var(--tracking-label);
		text-transform: uppercase;
		cursor: pointer;
	}

	.sentinel {
		height: 1px;
		flex: 0 0 auto;
	}

	.visually-hidden {
		position: absolute;
		width: 1px;
		height: 1px;
		overflow: hidden;
		clip-path: inset(50%);
		white-space: nowrap;
	}

	/* Inside the mobile drawer the shell (ThreeColumnLayout) owns the rail's
	   position, sizing and chrome; only the list's scroll behaviour is still
	   ours to tune -- it stops grabbing all the height and defers to the
	   drawer's own scroll. */
	@media (max-width: 700px) {
		.list {
			flex: 0 1 auto;
			max-height: var(--mobile-rail-list-max-height, 40vh);
			overflow-y: var(--mobile-rail-list-overflow, auto);
		}
	}
</style>
