<script lang="ts">
	import { tick, untrack } from 'svelte';
	import { goto } from '$app/navigation';
	import { page } from '$app/state';
	import { deserialize } from '$app/forms';
	import { getLocale } from '$lib/paraglide/runtime.js';
	import { m } from '$lib/paraglide/messages.js';
	import SessionArc, { type ArcItem } from '$lib/SessionArc.svelte';
	import DayRing from '$lib/practice/DayRing.svelte';
	import RunTiles, { type TriviaOutcome } from '$lib/practice/RunTiles.svelte';
	import Strikes from '$lib/practice/Strikes.svelte';
	import PotentialStrip from '$lib/practice/PotentialStrip.svelte';
	import { BeginNextSet } from '$lib/practice/beginNextSet.svelte';
	import { passageColorVar } from '$lib/passageColor';
	import {
		practiceSortToQuery,
		type PracticeSort
	} from '$lib/practiceSort';
	import type {
		GetActivePracticeSessionResponse,
		GetPracticeProgressResponse,
		GetPracticeSetsResponse,
		PracticeSet,
		PreviewPracticeSessionResponse
	} from '$lib/gen/vocab/v1/vocab_pb';
	import type { TriviaRun, TriviaRunSummary } from '$lib/gen/trivia/v1/trivia_pb';

	type SetRow = {
		sessionId: string;
		createdAt: string;
		completedAt: string;
		totalItems: number;
		anchorTitle: string;
		anchorTextId: string;
		movesUp: number;
		movesDown: number;
		accuracy: number;
		medianLatencyMs: number;
		items: ArcItem[];
	};

	let {
		sets: initial,
		sort,
		selectedSessionId = '',
		selectedTriviaRunId = '',
		timezone = 'UTC',
		preview,
		active,
		progress,
		activeTrivia,
		triviaRuns,
		triviaPersonalBest = 0
	}: {
		sets: GetPracticeSetsResponse | undefined;
		sort: PracticeSort;
		selectedSessionId?: string;
		selectedTriviaRunId?: string;
		timezone?: string;
		preview?: PreviewPracticeSessionResponse;
		active?: GetActivePracticeSessionResponse;
		progress?: GetPracticeProgressResponse;
		activeTrivia?: TriviaRun;
		triviaRuns?: TriviaRunSummary[];
		triviaPersonalBest?: number;
	} = $props();

	function toRows(list: readonly PracticeSet[] | undefined): SetRow[] {
		return (list ?? []).map((s) => ({
			sessionId: s.sessionId,
			createdAt: s.createdAt,
			completedAt: s.completedAt,
			totalItems: s.totalItems,
			anchorTitle: s.anchorTitle,
			anchorTextId: s.anchorTextId,
			movesUp: s.movesUp,
			movesDown: s.movesDown,
			accuracy: s.accuracy,
			medianLatencyMs: s.medianLatencyMs,
			items: s.items.map((i) => ({ section: i.section, completed: i.completed, outcome: i.outcome }))
		}));
	}

	// --- today ring + next-set slot -----------------------------------------
	const setsToday = $derived(progress?.weekRun?.currentWeek?.days.at(-1)?.setCount ?? 0);
	const usualToday = $derived(progress?.usualSetsPerDay ?? 5);
	const dayClosed = $derived(setsToday >= usualToday);
	const wordsUpToday = $derived(progress?.todayPromotions.length ?? 0);

	const isResuming = $derived(!!active?.active);
	const hasNextSlot = $derived(isResuming || !!preview?.available);
	const nextSetNumber = $derived(setsToday + (isResuming ? 0 : 1));
	const nextAnchorTitle = $derived(
		(isResuming ? active?.anchorTitle : preview?.anchorTitle) || m.practiceArcFocusGeneric()
	);
	const nextAnchorTextId = $derived(isResuming ? '' : (preview?.anchorTextId ?? ''));
	const nextItems = $derived<ArcItem[]>(
		isResuming
			? (active?.items ?? []).map((i) => ({ section: i.section, completed: i.completed }))
			: (preview?.items ?? []).map((i) => ({ section: i.section }))
	);
	const nextArcVariant = $derived(isResuming ? 'live' : 'empty');
	const beginNextSet = new BeginNextSet();

	// --- trivia slot ---------------------------------------------------------
	const triviaIsActive = $derived(!!activeTrivia);
	const triviaHistory = $derived((activeTrivia?.history ?? []) as TriviaOutcome[]);
	const triviaStrikesRemaining = $derived(activeTrivia?.strikesRemaining ?? 3);
	function enterTrivia() {
		goto('/practice/trivia');
	}

	// Seeded eagerly (SSR runs no effects) and re-seeded only when the sort
	// changes -- not merely because the pathname moved to another set.
	let loadedSort = $state(untrack(() => sort));
	let rows = $state<SetRow[]>(untrack(() => toRows(initial?.sets)));
	let hasNextPage = $state(untrack(() => initial?.hasNextPage ?? false));
	let loading = $state(false);

	$effect(() => {
		if (sort === loadedSort) return;
		loadedSort = sort;
		rows = toRows(initial?.sets);
		hasNextPage = initial?.hasNextPage ?? false;
	});

	const query = $derived(practiceSortToQuery(sort));
	const querySuffix = $derived(query === '' ? '' : `?${query}`);

	// --- day grouping -------------------------------------------------------
	const dayKeyFmt = $derived(new Intl.DateTimeFormat('en-CA', { timeZone: timezone }));
	const collapsedLabelFmt = $derived(
		new Intl.DateTimeFormat(getLocale(), { weekday: 'short', day: 'numeric', timeZone: timezone })
	);
	const todayKey = $derived(dayKeyFmt.format(new Date()));

	type SetDayRow = SetRow & { kind: 'set'; ts: string; setNumber: number };
	type RunDayRow = {
		kind: 'run';
		ts: string;
		runId: string;
		solvedCount: number;
		history: TriviaOutcome[];
	};
	type DayItem = SetDayRow | RunDayRow;
	type DaySection = {
		key: string;
		label: string;
		isToday: boolean;
		totalMovesUp: number;
		setCount: number;
		items: DayItem[];
	};
	// Sets and trivia runs share the Today list, interleaved newest-first by
	// completion time; only sets get a sequential "Set N" number (oldest = 1
	// within the day), trivia runs read by their ◆ tile strip alone.
	const daySections = $derived.by(() => {
		type MergedSet = SetRow & { kind: 'set'; ts: string };
		type MergedRun = Omit<RunDayRow, never>;
		const merged: (MergedSet | MergedRun)[] = [
			...rows.map((r) => ({ ...r, kind: 'set' as const, ts: r.completedAt || r.createdAt })),
			...(triviaRuns ?? []).map((r) => ({
				kind: 'run' as const,
				ts: r.completedAt,
				runId: r.runId,
				solvedCount: r.solvedCount,
				history: r.history as TriviaOutcome[]
			}))
		];
		merged.sort((a, b) => new Date(b.ts).getTime() - new Date(a.ts).getTime());

		const perDay = new Map<string, number>();
		for (const item of merged) {
			if (item.kind !== 'set') continue;
			const key = dayKeyFmt.format(new Date(item.ts));
			perDay.set(key, (perDay.get(key) ?? 0) + 1);
		}

		const out: DaySection[] = [];
		let bucket: DaySection | null = null;
		const seen = new Map<string, number>();
		for (const item of merged) {
			const key = dayKeyFmt.format(new Date(item.ts));
			if (!bucket || bucket.key !== key) {
				const isToday: boolean = key === todayKey;
				bucket = {
					key,
					isToday,
					totalMovesUp: 0,
					setCount: perDay.get(key) ?? 0,
					label: isToday
						? m.practiceRailToday()
						: collapsedLabelFmt.format(new Date(item.ts)).toUpperCase(),
					items: []
				};
				out.push(bucket);
			}
			if (item.kind === 'set') {
				const idx = (seen.get(key) ?? 0) + 1;
				seen.set(key, idx);
				bucket.totalMovesUp += item.movesUp;
				bucket.items.push({ ...item, setNumber: (perDay.get(key) ?? 0) - idx + 1 });
			} else {
				bucket.items.push(item);
			}
		}
		return out;
	});

	function tierColorVar(movesUp: number, movesDown: number): string {
		return movesUp >= movesDown ? 'var(--label-number)' : 'var(--label-tense)';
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
		const query = practiceSortToQuery(next);
		goto(`${page.url.pathname}${query === '' ? '' : `?${query}`}`, {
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
	const flatRows = $derived(rows);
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
		goto(`/practice/${next.sessionId}${querySuffix}`, {
			replaceState: true,
			noScroll: true,
			keepFocus: true
		});
	}

	// --- infinite scroll -------------------------------------------------
	let sentinelEl: HTMLDivElement | undefined = $state();
	let listEl: HTMLElement | undefined = $state();

	async function loadMore() {
		if (loading || !hasNextPage) return;
		loading = true;
		const formData = new FormData();
		formData.set('offset', String(rows.length));
		formData.set('sort', sort);
		try {
			const response = await fetch('/practice?/loadMoreSets', { method: 'POST', body: formData });
			const result = deserialize(await response.text());
			if (result.type !== 'success') throw new Error('load more failed');
			const payload = result.data as { sets: SetRow[]; hasNextPage: boolean };
			rows = [...rows, ...payload.sets];
			hasNextPage = payload.hasNextPage;
		} catch {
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
</script>

<svelte:window onkeydown={onWindowKeydown} onclick={onWindowClick} />

<nav class="rail" aria-label={m.practiceRailEyebrow()}>
	<div class="head">
		<DayRing
			setCount={setsToday}
			usual={usualToday}
			closed={dayClosed}
			ghost={hasNextSlot && !isResuming}
			innerBg="var(--sub-alt-color)"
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

	<div class="list" bind:this={listEl}>
		{#if hasNextSlot}
			<button
				type="button"
				class="next-slot"
				class:resuming={isResuming}
				aria-busy={beginNextSet.inFlight}
				onclick={beginNextSet.begin}
			>
				<span class="next-top">
					<span class="next-label">{m.practiceSetRowLabel({ n: nextSetNumber })}</span>
					<span class="next-hint">
						<kbd>↵</kbd>
						<span class="play">▶</span>
					</span>
				</span>
				<span class="next-passage">
					<i style={`background:var(${passageColorVar(nextAnchorTextId)})`}></i>
					<span class="next-title">{nextAnchorTitle}</span>
				</span>
				<SessionArc items={nextItems} size="rail" variant={nextArcVariant} current={active?.answeredCount ?? -1} />
			</button>
		{/if}

		<button
			type="button"
			class="trivia-slot"
			class:resuming={triviaIsActive}
			onclick={enterTrivia}
		>
			<span class="trivia-top">
				<span class="trivia-left">
					<i class="diamond" aria-hidden="true"></i>
					<span class="trivia-label">{m.triviaModeTitle()}</span>
					{#if !triviaIsActive}
						<span class="trivia-best">▲{triviaPersonalBest}</span>
					{/if}
				</span>
				{#if triviaIsActive}
					<Strikes remaining={triviaStrikesRemaining} size="9px" />
				{:else}
					<span class="play">▶</span>
				{/if}
			</span>
			{#if triviaIsActive}
				<RunTiles history={triviaHistory} showCurrent height="3px" gap="1.5px" />
			{:else}
				<PotentialStrip best={triviaPersonalBest} />
			{/if}
		</button>

		{#snippet setRow(row: SetDayRow)}
			{@const isSelected = row.sessionId === selectedSessionId}
			<a
				class="row"
				class:selected={isSelected}
				href={`/practice/${row.sessionId}${querySuffix}`}
				style={`--tier-color: ${tierColorVar(row.movesUp, row.movesDown)}`}
				aria-current={isSelected ? 'page' : undefined}
			>
				<span class="row-text">
					<span class="row-top">
						<span class="set-label">{m.practiceSetRowLabel({ n: row.setNumber })}</span>
						<span class="row-up">↑{row.movesUp}</span>
					</span>
					<span class="row-passage">
						<i style={`background:var(${passageColorVar(row.anchorTextId)})`}></i>
						<span class="row-title">{row.anchorTitle}</span>
					</span>
					<SessionArc items={row.items} size="rail" variant="historical" />
				</span>
				<span class="accent" aria-hidden="true"></span>
			</a>
		{/snippet}

		{#snippet runRow(item: RunDayRow)}
			{@const isSelected = item.runId === selectedTriviaRunId}
			<a
				class="run-row"
				class:selected={isSelected}
				href={`/practice/trivia/${item.runId}`}
				aria-current={isSelected ? 'page' : undefined}
			>
				<i class="diamond" aria-hidden="true"></i>
				<RunTiles history={item.history} height="6px" gap="1.5px" />
				<span class="run-n">{item.solvedCount}</span>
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
				{#each section.items as item (item.kind === 'set' ? item.sessionId : item.runId)}
					{#if item.kind === 'set'}
						{@render setRow(item)}
					{:else}
						{@render runRow(item)}
					{/if}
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

	.head {
		display: flex;
		align-items: center;
		flex: 0 0 auto;
		gap: 0.75rem;
		padding: 1.125rem 1rem 0.875rem;
		border-bottom: 1px solid color-mix(in srgb, var(--sub-color) 30%, transparent);
	}

	.today-label {
		font-family: var(--font-mono);
		font-size: 0.6563rem;
		letter-spacing: 0.1em;
		text-transform: uppercase;
		color: var(--text-color);
	}

	.up-today {
		margin-left: auto;
		font-family: var(--font-mono);
		font-size: 0.875rem;
		font-weight: 600;
		color: var(--label-number);
	}

	.sort {
		position: relative;
		font-family: var(--font-mono);
		font-size: 0.5625rem;
		letter-spacing: 0.06em;
		text-transform: uppercase;
	}

	.sort-trigger {
		display: flex;
		align-items: center;
		justify-content: center;
		padding: 0.3125rem;
		border: 1px solid transparent;
		border-radius: 4px;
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
		border-radius: 4px;
		background: var(--sub-alt-color);
		box-shadow: 0 8px 24px color-mix(in srgb, var(--bg-color) 70%, transparent);
		list-style: none;
	}

	.sort-option {
		display: block;
		width: 100%;
		padding: 0.4rem 0.5rem;
		border: none;
		border-radius: 3px;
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
		padding: 0.5rem 0.75rem;
	}

	.next-slot {
		display: flex;
		flex-direction: column;
		gap: 0.3125rem;
		width: 100%;
		margin-bottom: 4px;
		padding: 0.5625rem 0.625rem;
		border: 1.5px dashed var(--main-color);
		border-radius: 4px;
		background: transparent;
		color: var(--text-color);
		text-align: left;
		cursor: pointer;
	}

	.next-slot:hover {
		border-style: solid;
		background: color-mix(in srgb, var(--main-color) 7%, transparent);
	}

	.next-slot.resuming {
		border-style: solid;
		background: color-mix(in srgb, var(--main-color) 6%, transparent);
	}

	.next-slot[aria-busy='true'] {
		opacity: 0.7;
		pointer-events: none;
	}

	.next-top {
		display: flex;
		align-items: center;
		justify-content: space-between;
	}

	.next-label {
		font-size: 0.875rem;
	}

	.next-hint {
		display: flex;
		align-items: center;
		gap: 0.375rem;
	}

	.next-hint kbd {
		padding: 1px 5px;
		border: 1px solid var(--sub-color);
		border-radius: 3px;
		font-family: var(--font-mono);
		font-size: 0.59375rem;
		color: color-mix(in srgb, var(--sub-color) 80%, var(--bg-color));
	}

	.next-hint .play {
		font-size: 0.8125rem;
		color: var(--main-color);
	}

	.trivia-slot {
		display: flex;
		flex-direction: column;
		gap: 0.375rem;
		width: 100%;
		margin-bottom: 6px;
		padding: 0.5625rem 0.625rem;
		border: 1.5px dashed var(--main-color);
		border-radius: 4px;
		background: transparent;
		color: var(--text-color);
		text-align: left;
		cursor: pointer;
	}

	.trivia-slot:hover {
		border-style: solid;
		background: color-mix(in srgb, var(--main-color) 7%, transparent);
	}

	.trivia-slot.resuming {
		border-style: solid;
		background: color-mix(in srgb, var(--main-color) 6%, transparent);
	}

	.trivia-top {
		display: flex;
		align-items: center;
		justify-content: space-between;
	}

	.trivia-left {
		display: flex;
		align-items: center;
		gap: 0.5625rem;
		min-width: 0;
	}

	.diamond {
		width: 7px;
		height: 7px;
		flex: none;
		background: var(--main-color);
		transform: rotate(45deg);
	}

	.trivia-label {
		font-size: 0.875rem;
	}

	.trivia-best {
		font-family: var(--font-mono);
		font-size: 0.75rem;
		color: color-mix(in srgb, var(--sub-color) 80%, var(--bg-color));
	}

	.trivia-slot .play {
		font-size: 0.8125rem;
		color: var(--main-color);
	}

	.run-row {
		display: flex;
		align-items: center;
		gap: 0.625rem;
		padding: 0.625rem;
		border-radius: 4px;
		background: color-mix(in srgb, var(--main-color) 6%, transparent);
		text-decoration: none;
		color: var(--text-color);
	}

	.run-row:hover {
		background: color-mix(in srgb, var(--main-color) 10%, transparent);
	}

	.run-row.selected {
		background: color-mix(in srgb, var(--main-color) 12%, var(--sub-alt-color));
		box-shadow: inset 2px 0 0 var(--main-color);
	}

	.run-n {
		font-family: var(--font-mono);
		font-size: 0.75rem;
		font-weight: 600;
		color: var(--main-color);
	}

	.next-passage,
	.row-passage {
		display: flex;
		align-items: center;
		gap: 0.375rem;
		min-width: 0;
	}

	.next-passage i,
	.row-passage i {
		width: 7px;
		height: 7px;
		flex: none;
		border-radius: 2px;
	}

	.next-title,
	.row-title {
		overflow: hidden;
		font-family: var(--font-body);
		font-style: italic;
		font-size: 0.78125rem;
		color: color-mix(in srgb, var(--sub-color) 80%, var(--bg-color));
		text-overflow: ellipsis;
		white-space: nowrap;
	}

	.day-collapsed {
		display: flex;
		width: 100%;
		justify-content: space-between;
		margin: 0.5rem 0.625rem 0.25rem;
		padding: 0.5rem 0 0.25rem;
		border: 0;
		border-top: 1px solid color-mix(in srgb, var(--sub-color) 30%, transparent);
		background: none;
		font-family: var(--font-mono);
		font-size: 0.5625rem;
		letter-spacing: 0.06em;
		text-transform: uppercase;
		color: color-mix(in srgb, var(--sub-color) 60%, var(--bg-color));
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
		padding: 0.5rem 0.625rem;
		border-radius: 4px;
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
		font-family: var(--font-body);
		font-size: 0.875rem;
		color: var(--text-color);
	}

	.row-up {
		font-family: var(--font-mono);
		font-size: 0.75rem;
		font-weight: 600;
		color: var(--label-number);
	}

	.accent {
		align-self: stretch;
		width: 6px;
		min-height: 2rem;
		flex: 0 0 auto;
		border-radius: 2px;
		background: var(--tier-color);
	}

	.empty {
		margin: 1rem 0.625rem 0.5rem;
		font-family: var(--font-display);
		font-style: italic;
		font-size: 0.875rem;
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
