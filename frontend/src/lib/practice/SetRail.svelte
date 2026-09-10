<script lang="ts">
	import { tick, untrack } from 'svelte';
	import { goto } from '$app/navigation';
	import { page } from '$app/state';
	import { deserialize } from '$app/forms';
	import { getLocale } from '$lib/paraglide/runtime.js';
	import { m } from '$lib/paraglide/messages.js';
	import SessionArc, { type ArcItem } from '$lib/SessionArc.svelte';
	import MovementSummary from '$lib/practice/MovementSummary.svelte';
	import {
		practiceSortToQuery,
		type PracticeSort
	} from '$lib/practiceSort';
	import type { GetPracticeSetsResponse, PracticeSet } from '$lib/gen/vocab/v1/vocab_pb';

	type SetRow = {
		sessionId: string;
		createdAt: string;
		completedAt: string;
		totalItems: number;
		anchorTitle: string;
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
		timezone = 'UTC'
	}: {
		sets: GetPracticeSetsResponse | undefined;
		sort: PracticeSort;
		selectedSessionId?: string;
		timezone?: string;
	} = $props();

	function toRows(list: readonly PracticeSet[] | undefined): SetRow[] {
		return (list ?? []).map((s) => ({
			sessionId: s.sessionId,
			createdAt: s.createdAt,
			completedAt: s.completedAt,
			totalItems: s.totalItems,
			anchorTitle: s.anchorTitle,
			movesUp: s.movesUp,
			movesDown: s.movesDown,
			accuracy: s.accuracy,
			medianLatencyMs: s.medianLatencyMs,
			items: s.items.map((i) => ({ section: i.section, completed: i.completed, outcome: i.outcome }))
		}));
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

	const totalCount = $derived(initial?.totalCount ?? 0);
	const query = $derived(practiceSortToQuery(sort));
	const querySuffix = $derived(query === '' ? '' : `?${query}`);

	// --- day grouping -------------------------------------------------------
	const dayKeyFmt = $derived(new Intl.DateTimeFormat('en-CA', { timeZone: timezone }));
	const dayLabelFmt = $derived(
		new Intl.DateTimeFormat(getLocale(), {
			weekday: 'long',
			day: 'numeric',
			month: 'short',
			timeZone: timezone
		})
	);
	const timeFmt = $derived(
		new Intl.DateTimeFormat(getLocale(), {
			hour: '2-digit',
			minute: '2-digit',
			hour12: false,
			timeZone: timezone
		})
	);
	const todayKey = $derived(dayKeyFmt.format(new Date()));

	type DaySection = { key: string; label: string; rows: (SetRow & { setNumber: number })[] };
	const daySections = $derived.by(() => {
		const out: DaySection[] = [];
		let bucket: DaySection | null = null;
		// Number sets within a day, oldest = 1. rows arrive newest-first, so
		// count how many share the day and index down.
		const perDay = new Map<string, number>();
		for (const r of rows) {
			const key = dayKeyFmt.format(new Date(r.createdAt));
			perDay.set(key, (perDay.get(key) ?? 0) + 1);
		}
		const seen = new Map<string, number>();
		for (const r of rows) {
			const key = dayKeyFmt.format(new Date(r.createdAt));
			if (!bucket || bucket.key !== key) {
				bucket = {
					key,
					label: key === todayKey ? m.practiceRailToday() : dayLabelFmt.format(new Date(r.createdAt)),
					rows: []
				};
				out.push(bucket);
			}
			const idx = (seen.get(key) ?? 0) + 1;
			seen.set(key, idx);
			bucket.rows.push({ ...r, setNumber: (perDay.get(key) ?? 0) - idx + 1 });
		}
		return out;
	});

	function tierColorVar(movesUp: number, movesDown: number): string {
		return movesUp >= movesDown ? 'var(--label-number)' : 'var(--label-tense)';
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
		<div class="title-line">
			<span class="eyebrow">{m.practiceRailEyebrow()}</span>
			<span class="total">{m.practiceRailCount({ count: totalCount })}</span>
		</div>

		<div class="control-line">
			<div class="sort" bind:this={sortRoot}>
				<button
					bind:this={sortTrigger}
					type="button"
					class="sort-trigger"
					aria-haspopup="listbox"
					aria-expanded={sortOpen}
					onclick={toggleSortMenu}
				>
					<span>{sortLabel}</span>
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
	</div>

	<div class="list" bind:this={listEl}>
		{#each daySections as section (section.key)}
			<p class="day-heading">{section.label}</p>
			{#each section.rows as row (row.sessionId)}
				{@const isSelected = row.sessionId === selectedSessionId}
				{@const correctCount = row.items.filter((item) => item.outcome === 'correct').length}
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
							<span class="time">{timeFmt.format(new Date(row.createdAt))}</span>
						</span>
						<SessionArc items={row.items} size="rail" variant="historical" />
						<span class="outcome">
							<MovementSummary up={row.movesUp} down={row.movesDown} />
							<span
								class="score"
								aria-label={m.practiceRailScore({ correct: correctCount, total: row.totalItems })}
							>
								{correctCount}/{row.totalItems}
							</span>
						</span>
					</span>
					<span class="accent" aria-hidden="true"></span>
				</a>
			{/each}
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
		font-size: 0.6875rem;
		letter-spacing: 0.12em;
		text-transform: uppercase;
		color: var(--sub-color);
	}

	.total {
		font-family: var(--font-mono);
		font-size: 0.625rem;
		color: color-mix(in srgb, var(--sub-color) 70%, var(--bg-color));
	}

	.control-line {
		display: flex;
		align-items: center;
		justify-content: flex-end;
	}

	.sort {
		position: relative;
		max-width: 100%;
		font-family: var(--font-mono);
		font-size: 0.5625rem;
		letter-spacing: 0.06em;
		text-transform: uppercase;
	}

	.sort-trigger {
		display: flex;
		align-items: center;
		gap: 0.375rem;
		max-width: 100%;
		padding: 0.25rem 0.375rem 0.25rem 0.5rem;
		border: 1px solid transparent;
		border-radius: 4px;
		background: none;
		color: color-mix(in srgb, var(--sub-color) 70%, var(--bg-color));
		font: inherit;
		letter-spacing: inherit;
		text-transform: inherit;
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

	.day-heading {
		margin: 0.75rem 0.625rem 0.25rem;
		font-family: var(--font-mono);
		font-size: 0.5625rem;
		letter-spacing: 0.08em;
		text-transform: uppercase;
		color: color-mix(in srgb, var(--sub-color) 60%, var(--bg-color));
	}

	.day-heading:first-child {
		margin-top: 0.25rem;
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

	.row.selected .set-label {
		color: var(--main-color);
	}

	.row.selected .time,
	.row.selected .outcome {
		color: var(--main-color);
	}

	.row-text {
		display: flex;
		min-width: 0;
		flex: 1;
		flex-direction: column;
		gap: 3px;
	}

	.row-top {
		display: flex;
		align-items: center;
		justify-content: space-between;
		gap: 0.5rem;
	}

	.set-label {
		font-family: var(--font-body);
		font-size: 0.875rem;
		color: var(--text-color);
	}

	.time {
		font-family: var(--font-mono);
		font-size: 0.5625rem;
		color: color-mix(in srgb, var(--sub-color) 70%, var(--bg-color));
	}

	.outcome {
		display: flex;
		align-items: baseline;
		justify-content: space-between;
		gap: 0.5rem;
		font-family: var(--font-mono);
		font-size: 0.5625rem;
		letter-spacing: 0.04em;
		text-transform: uppercase;
		color: color-mix(in srgb, var(--sub-color) 70%, var(--bg-color));
	}

	.score {
		font-variant-numeric: tabular-nums;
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
