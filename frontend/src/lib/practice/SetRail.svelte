<script lang="ts">
	import { tick, untrack } from 'svelte';
	import { goto } from '$app/navigation';
	import { page } from '$app/state';
	import BrandLockup from '$lib/BrandLockup.svelte';
	import LanguageFilter from '$lib/LanguageFilter.svelte';
	import { deserialize } from '$app/forms';
	import { getLocale } from '$lib/paraglide/runtime.js';
	import { m } from '$lib/paraglide/messages.js';
	import SessionArc, { type ArcItem } from '$lib/SessionArc.svelte';
	import DayRing from '$lib/practice/DayRing.svelte';
	import { passageColorVar } from '$lib/passageColor';
	import { formatClock } from '$lib/formatClock';
	import { toVideoRailSet, videoSetHref, type VideoRailSet } from '$lib/practice/videoSets';
	import {
		EXCERPTS_PER_DAY,
		excerptLabels,
		type ExcerptLabel,
		type LibraryVideo
	} from '$lib/practice/library';
	import type { ListSetsResponse } from '$lib/gen/practice/v1/practice_pb';
	import {
		practiceSortToQuery,
		type PracticeSort
	} from '$lib/practiceSort';
	import type { GetPracticeProgressResponse } from '$lib/gen/vocab/v1/vocab_pb';

	// The excerpt-set history. sessionId is the video set id and startMillis
	// the excerpt start (-1 without audio timings).
	type SetRow = {
		sessionId: string;
		href: string;
		startMillis: number;
		createdAt: string;
		completedAt: string;
		anchorTitle: string;
		anchorTextId: string;
		movesUp: number;
		movesDown: number;
		items: ArcItem[];
	};

	let {
		videoSets: initialVideo,
		sort,
		selectedSessionId = '',
		timezone = 'UTC',
		progress,
		library
	}: {
		videoSets?: ListSetsResponse;
		sort: PracticeSort;
		selectedSessionId?: string;
		timezone?: string;
		progress?: GetPracticeProgressResponse;
		// Streamed from the layout; names each row "Excerpt n of N" once it lands.
		library?: Promise<LibraryVideo[]>;
	} = $props();

	// Abandoned sets are left out of the history.
	function toVideoRows(list: readonly VideoRailSet[]): SetRow[] {
		return list
			.filter((s) => s.status !== 'abandoned')
			.map((s) => ({
				sessionId: s.setId,
				href: videoSetHref(s),
				startMillis: s.startMillis,
				createdAt: s.createdAt,
				completedAt: s.completedAt,
				anchorTitle: s.title,
				anchorTextId: s.textId,
				movesUp: s.movesUp,
				movesDown: s.movesDown,
				items: s.items
			}));
	}
	const initialVideoRows = (v: ListSetsResponse | undefined) =>
		toVideoRows((v?.sets ?? []).map(toVideoRailSet));

	let labels = $state<Record<string, ExcerptLabel>>({});
	$effect(() => {
		let live = true;
		library?.then((videos) => {
			if (live) labels = excerptLabels(videos);
		});
		return () => {
			live = false;
		};
	});

	// --- today ring (completed excerpts against the daily goal) -------------
	const excerptsToday = $derived(progress?.excerptWeekRun?.currentWeek?.days.at(-1)?.setCount ?? 0);
	const dayClosed = $derived(excerptsToday >= EXCERPTS_PER_DAY);
	const wordsUpToday = $derived(progress?.todayPromotions.length ?? 0);

	// Seeded eagerly (SSR runs no effects) and re-seeded only when the sort or
	// study language changes -- not merely because the pathname moved to
	// another set.
	const seedKey = $derived(`${sort}|${page.data.studyLanguage ?? ''}`);
	let loadedKey = $state(untrack(() => seedKey));
	let rows = $state<SetRow[]>(untrack(() => initialVideoRows(initialVideo)));
	// Raw count fetched, abandoned sets included, for the next offset.
	let videoFetched = $state(untrack(() => initialVideo?.sets.length ?? 0));
	let videoHasMore = $state(untrack(() => initialVideo?.hasMore ?? false));
	let loading = $state(false);

	$effect(() => {
		if (seedKey === loadedKey) return;
		loadedKey = seedKey;
		rows = initialVideoRows(initialVideo);
		videoFetched = initialVideo?.sets.length ?? 0;
		videoHasMore = initialVideo?.hasMore ?? false;
	});

	const query = $derived(practiceSortToQuery(sort));
	const querySuffix = $derived(query === '' ? '' : `?${query}`);

	// --- day grouping -------------------------------------------------------
	const dayKeyFmt = $derived(new Intl.DateTimeFormat('en-CA', { timeZone: timezone }));
	const collapsedLabelFmt = $derived(
		new Intl.DateTimeFormat(getLocale(), { weekday: 'short', day: 'numeric', timeZone: timezone })
	);
	const todayKey = $derived(dayKeyFmt.format(new Date()));

	type SetDayRow = SetRow & { ts: string };
	type DaySection = {
		key: string;
		label: string;
		isToday: boolean;
		totalMovesUp: number;
		setCount: number;
		items: SetDayRow[];
	};
	// Day headers read "{excerpts} · ↑{words}".
	const daySections = $derived.by(() => {
		const direction = sort === 'oldest' ? 1 : -1;
		const merged = rows.map((r) => ({ ...r, ts: r.completedAt || r.createdAt }));
		merged.sort((a, b) => direction * (new Date(a.ts).getTime() - new Date(b.ts).getTime()));

		const out: DaySection[] = [];
		let bucket: DaySection | null = null;
		for (const item of merged) {
			const key = dayKeyFmt.format(new Date(item.ts));
			if (!bucket || bucket.key !== key) {
				const isToday: boolean = key === todayKey;
				bucket = {
					key,
					isToday,
					totalMovesUp: 0,
					setCount: 0,
					label: isToday
						? m.practiceRailToday()
						: collapsedLabelFmt.format(new Date(item.ts)).toUpperCase(),
					items: []
				};
				out.push(bucket);
			}
			bucket.setCount++;
			bucket.totalMovesUp += item.movesUp;
			bucket.items.push(item);
		}
		return out;
	});

	function tierColorVar(movesUp: number, movesDown: number): string {
		return movesUp >= movesDown ? 'var(--success-color)' : 'var(--label-tense)';
	}

	// Earlier days collapse to one summary line; clicking it expands that
	// day's full rows in place (a second click re-collapses). Today's rows
	// are always shown in full.
	let expandedDays = $state<Set<string>>(new Set());
	function toggleDay(key: string) {
		const next = new Set(expandedDays);
		if (next.has(key)) next.delete(key);
		else next.add(key);
		expandedDays = next;
	}

	// --- sort menu (same anatomy as VocabRail) -----------------------------
	let sortOpen = $state(false);
	let sortRoot: HTMLDivElement | undefined = $state();
	let sortTrigger: HTMLButtonElement | undefined = $state();

	const SORT_OPTIONS: { value: PracticeSort; label: () => string }[] = [
		{ value: '', label: () => m.practiceRailSortNewest() },
		{ value: 'oldest', label: () => m.practiceRailSortOldest() }
	];
	const sortLabel = $derived(
		(SORT_OPTIONS.find((o) => o.value === sort) ?? SORT_OPTIONS[0]).label()
	);

	function applySort(next: PracticeSort) {
		// Keeps other params (the hub's ?f= filter chip).
		const url = new URL(page.url);
		url.searchParams.delete('sort');
		for (const [key, value] of new URLSearchParams(practiceSortToQuery(next))) url.searchParams.set(key, value);
		goto(`${url.pathname}${url.search}`, {
			keepFocus: true,
			noScroll: true
		});
	}

	function closeSort(restoreFocus = false) {
		sortOpen = false;
		if (restoreFocus) sortTrigger?.focus();
	}

	function selectSort(value: PracticeSort) {
		closeSort(true);
		applySort(value);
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
			closeSort(true);
		} else if (event.key === 'Enter' || event.key === ' ') {
			event.preventDefault();
			(event.currentTarget as HTMLButtonElement).click();
		}
	}

	async function toggleSortMenu() {
		sortOpen = !sortOpen;
		if (sortOpen) {
			await tick();
			sortRoot?.querySelector<HTMLButtonElement>('[role="option"]')?.focus();
		}
	}

	function onWindowClick(event: MouseEvent) {
		if (sortOpen && sortRoot && !sortRoot.contains(event.target as Node)) closeSort();
	}

	// --- keyboard: up/down step through set rows --------------------------
	const flatRows = $derived(daySections.flatMap((section) => section.items));
	function onWindowKeydown(event: KeyboardEvent) {
		const target = event.target as HTMLElement | null;
		if (event.key === 'Escape' && sortOpen) {
			event.preventDefault();
			closeSort(true);
			return;
		}
		if (sortRoot?.contains(target)) return;
		const typing = target !== null && (target.tagName === 'INPUT' || target.tagName === 'TEXTAREA');
		if (typing || (event.key !== 'ArrowDown' && event.key !== 'ArrowUp')) return;
		if (flatRows.length === 0) return;
		event.preventDefault();
		const current = flatRows.findIndex((r) => r.sessionId === selectedSessionId);
		const step = event.key === 'ArrowDown' ? 1 : -1;
		const nextIndex =
			current === -1
				? step === 1
					? 0
					: flatRows.length - 1
				: Math.min(Math.max(current + step, 0), flatRows.length - 1);
		const next = flatRows[nextIndex];
		if (!next || next.sessionId === selectedSessionId) return;
		goto(`${next.href}${querySuffix}`, {
			replaceState: true,
			noScroll: true,
			keepFocus: true
		});
	}

	// --- infinite scroll -------------------------------------------------
	let sentinelEl: HTMLDivElement | undefined = $state();
	let listEl: HTMLElement | undefined = $state();

	async function loadMore() {
		if (loading || !videoHasMore) return;
		loading = true;
		const formData = new FormData();
		formData.set('offset', String(videoFetched));
		formData.set('sort', sort);
		formData.set('lang', page.data.studyLanguage);
		try {
			const response = await fetch('/practice?/loadMoreSets', { method: 'POST', body: formData });
			const result = deserialize(await response.text());
			if (result.type !== 'success') throw new Error('load more failed');
			const payload = result.data as { videoSets: VideoRailSet[]; videoHasMore: boolean };
			rows = [...rows, ...toVideoRows(payload.videoSets)];
			videoFetched += payload.videoSets.length;
			videoHasMore = payload.videoHasMore;
		} catch {
			videoHasMore = false;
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
</script>

<svelte:window onkeydown={onWindowKeydown} onclick={onWindowClick} />

<nav class="rail" aria-label={m.practiceRailEyebrow()}>
	<!-- Same lockup as the texts rail. -->
	<div class="lockup">
		<BrandLockup size={20} wordmarkSize="1.125rem" gap="0.5rem" glyph="var(--sub-alt-color)" />
	</div>
	<div class="head">
		<DayRing
			setCount={excerptsToday}
			usual={EXCERPTS_PER_DAY}
			closed={dayClosed}
			innerBg="var(--sub-alt-color)"
			label={m.practiceDayRingExcerptLabel({ count: excerptsToday, usual: EXCERPTS_PER_DAY })}
		/>
		<span class="today-label">{m.practiceRailToday()}</span>
		<span class="up-today">↑{wordsUpToday}</span>
		<div class="sort" bind:this={sortRoot}>
			<button
				bind:this={sortTrigger}
				type="button"
				class="sort-trigger"
				aria-haspopup="listbox"
				aria-expanded={sortOpen}
				aria-label={sortLabel}
				onclick={toggleSortMenu}
			>
				<svg class:open={sortOpen} viewBox="0 0 10 6" aria-hidden="true">
					<path
						d="m1 1 4 4 4-4"
						fill="none"
						stroke="currentColor"
						stroke-linecap="round"
						stroke-linejoin="round"
					/>
				</svg>
			</button>
			{#if sortOpen}
				<ul class="sort-menu" role="listbox" aria-label={sortLabel}>
					{#each SORT_OPTIONS as option (option.value)}
						<li>
							<button
								type="button"
								class="sort-option"
								class:active={sort === option.value}
								role="option"
								aria-selected={sort === option.value}
								onclick={() => selectSort(option.value)}
								onkeydown={onSortOptionKeydown}
							>
								{option.label()}
							</button>
						</li>
					{/each}
				</ul>
			{/if}
		</div>
	</div>

	<div class="language-row">
		<LanguageFilter compact />
	</div>

	<div class="list" bind:this={listEl}>
		{#snippet setRow(row: SetDayRow)}
			{@const isSelected = row.sessionId === selectedSessionId}
			{@const label = labels[row.sessionId]}
			<a
				class="row"
				class:selected={isSelected}
				href={`${row.href}${querySuffix}`}
				style={`--tier-color: ${tierColorVar(row.movesUp, row.movesDown)}`}
				aria-current={isSelected ? 'page' : undefined}
			>
				<span class="row-text">
					<span class="row-top">
						<span class="set-label">
							{#if label}
								{m.practiceExcerptRowLabel({ n: label.number })}
								<span class="row-of">{m.practiceExcerptRowOf({ total: label.total })}</span>
							{:else}
								{m.practiceRailVideoSet()}
							{/if}
							{#if row.startMillis >= 0}
								<span class="row-start">▶ {formatClock(row.startMillis)}</span>
							{/if}
						</span>
						<span class="row-up">↑{row.movesUp}</span>
					</span>
					<span class="row-passage">
						<b
							class="video-marker"
							style={`border-left-color:var(${passageColorVar(row.anchorTextId)})`}
							aria-hidden="true"
						></b>
						<span class="row-title">{row.anchorTitle}</span>
					</span>
					<SessionArc items={row.items} size="rail" variant="historical" />
				</span>
				<span class="accent" aria-hidden="true"></span>
			</a>
		{/snippet}

		{#each daySections as section (section.key)}
			{#if section.isToday || expandedDays.has(section.key)}
				{#if !section.isToday}
					<button type="button" class="day-collapsed expanded" onclick={() => toggleDay(section.key)}>
						<span>{section.label}</span>
						<span>{section.setCount} · ↑{section.totalMovesUp}</span>
					</button>
				{/if}
				{#each section.items as item (item.sessionId)}
					{@render setRow(item)}
				{/each}
			{:else}
				<button type="button" class="day-collapsed" onclick={() => toggleDay(section.key)}>
					<span>{section.label}</span>
					<span>{section.setCount} · ↑{section.totalMovesUp}</span>
				</button>
			{/if}
		{/each}

		{#if rows.length === 0}
			<p class="empty">{m.practiceRailEmpty()}</p>
		{/if}

		{#if videoHasMore}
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

	.lockup {
		flex: 0 0 auto;
		padding: 1.375rem 1rem 0.25rem 1rem;
	}

	.head {
		display: flex;
		align-items: center;
		flex: 0 0 auto;
		gap: 0.75rem;
		padding: 1.125rem 1rem 0.875rem;
		border-bottom: 1px solid color-mix(in srgb, var(--sub-color) 55%, transparent);
	}

	/* Hidden (no padding or rule) when the learner has a single language and
	   LanguageFilter renders nothing. */
	.language-row {
		flex: 0 0 auto;
		padding: 0 1rem 0.75rem;
		border-bottom: 1px solid color-mix(in srgb, var(--sub-color) 55%, transparent);
	}

	.language-row:empty {
		display: none;
	}

	.today-label {
		font-family: var(--font-mono);
		font-size: var(--text-label-sm);
		letter-spacing: var(--tracking-label);
		text-transform: uppercase;
		color: var(--text-color);
	}

	.up-today {
		margin-left: auto;
		font-family: var(--font-mono);
		font-size: var(--text-body-md);
		font-weight: 600;
		color: var(--success-color);
	}

	.sort {
		position: relative;
		font-family: var(--font-mono);
		font-size: var(--text-label-sm);
		letter-spacing: var(--tracking-label);
		text-transform: uppercase;
	}

	.sort-trigger {
		display: flex;
		align-items: center;
		justify-content: center;
		padding: 0.3125rem;
		border: 1px solid transparent;
		border-radius: var(--radius-sm);
		background: none;
		color: color-mix(in srgb, var(--sub-color) 70%, var(--bg-color));
		cursor: pointer;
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

	.list {
		display: flex;
		flex: 1 1 auto;
		flex-direction: column;
		gap: 2px;
		min-height: 0;
		overflow-y: auto;
		padding: 0.5rem 0.5rem;
	}

	.row-passage {
		display: flex;
		align-items: center;
		gap: 0.375rem;
		min-width: 0;
	}

	.row-title {
		overflow: hidden;
		font-family: var(--font-body);
		font-style: italic;
		font-size: var(--text-body-sm);
		color: color-mix(in srgb, var(--sub-color) 80%, var(--bg-color));
		text-overflow: ellipsis;
		white-space: nowrap;
	}

	.day-collapsed {
		display: flex;
		align-self: stretch;
		justify-content: space-between;
		margin: 0.5rem 0.5rem 0.25rem;
		padding: 0.5rem 0 0.25rem;
		border: 0;
		border-top: 1px solid color-mix(in srgb, var(--sub-color) 55%, transparent);
		background: none;
		font-family: var(--font-mono);
		font-size: var(--text-label-md);
		letter-spacing: var(--tracking-label);
		text-transform: uppercase;
		color: color-mix(in srgb, var(--sub-color) 90%, var(--text-color));
		cursor: pointer;
	}

	.day-collapsed:hover {
		color: var(--main-color);
	}

	.day-collapsed.expanded {
		color: var(--main-color);
	}

	.row {
		display: flex;
		align-items: center;
		justify-content: space-between;
		gap: 0.5rem;
		padding: 0.5rem 0.5rem;
		border-radius: var(--radius-sm);
		background: color-mix(in srgb, var(--tier-color) 6%, transparent);
		text-decoration: none;
	}

	.row:hover {
		background: color-mix(in srgb, var(--tier-color) 10%, transparent);
	}

	.row.selected {
		background: color-mix(in srgb, var(--tier-color) 9%, var(--sub-alt-color));
		box-shadow: inset 2px 0 0 var(--main-color);
	}

	.row.selected .set-label,
	.row.selected .row-up {
		color: var(--main-color);
	}

	.row-text {
		display: flex;
		min-width: 0;
		flex: 1;
		flex-direction: column;
		gap: 4px;
	}

	.row-top {
		display: flex;
		align-items: baseline;
		justify-content: space-between;
		gap: 0.5rem;
	}

	.set-label {
		display: flex;
		align-items: baseline;
		gap: 0.4375rem;
		font-family: var(--font-body);
		font-size: var(--text-body-md);
		color: var(--text-color);
	}

	.row-of {
		font-family: var(--font-mono);
		font-size: var(--text-label-sm);
		color: color-mix(in srgb, var(--sub-color) 80%, var(--text-color));
	}

	.row-start {
		font-family: var(--font-mono);
		font-size: var(--text-label-sm);
		color: color-mix(in srgb, var(--sub-color) 80%, var(--text-color));
	}

	/* Video sets: a play triangle in the passage colour instead of the square. */
	.video-marker {
		width: 0;
		height: 0;
		flex: none;
		border-top: 4px solid transparent;
		border-bottom: 4px solid transparent;
		border-left: 7px solid var(--sub-color);
	}

	.row-up {
		font-family: var(--font-mono);
		font-size: var(--text-label-md);
		font-weight: 600;
		color: var(--success-color);
	}

	.accent {
		align-self: stretch;
		width: 6px;
		min-height: 2rem;
		flex: 0 0 auto;
		border-radius: var(--radius-xs);
		background: var(--tier-color);
	}

	.empty {
		margin: 1rem 0.625rem 0.5rem;
		font-family: var(--font-display);
		font-style: italic;
		font-size: var(--text-body-md);
		color: var(--sub-color);
	}

	.sentinel {
		height: 1px;
		flex: 0 0 auto;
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
