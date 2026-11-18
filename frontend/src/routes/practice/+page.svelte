<script lang="ts">
	import { page } from '$app/state';
	import { replaceState } from '$app/navigation';
	import { getLocale } from '$lib/paraglide/runtime.js';
	import { m } from '$lib/paraglide/messages.js';
	import WeekRun from '$lib/practice/WeekRun.svelte';
	import DayRing from '$lib/practice/DayRing.svelte';
	import ContinueCard from '$lib/practice/hub/ContinueCard.svelte';
	import VideoCard from '$lib/practice/hub/VideoCard.svelte';
	import {
		EXCERPTS_PER_DAY,
		LIBRARY_FILTERS,
		featuredVideo,
		matchesFilter,
		readLibraryFilter,
		wordsMovedSince,
		type LibraryFilter,
		type LibraryVideo
	} from '$lib/practice/library';
	import type { PageData } from './$types';

	let { data }: { data: PageData } = $props();

	// Weeks kept and the day rings count completed excerpts.
	const run = $derived(data.progress?.excerptWeekRun);
	const weeksKept = $derived(run?.weeksKept ?? 0);
	const recentWeeks = $derived(run?.recentWeeks ?? []);
	const weekDays = $derived(run?.currentWeek?.days ?? []);
	const excerptsThisWeek = $derived(weekDays.reduce((sum, d) => sum + d.setCount, 0));

	// Mon-Sun day rings: currentWeek.days runs Monday..today (partial week),
	// so day 0 is Monday and any day after the last entry is a not-yet-here
	// future day, shown as a flat disc with no count.
	type DayCell = { date: string; count: number; initial: string; isToday: boolean; isFuture: boolean };
	function addDaysUTC(dateStr: string, n: number): string {
		const [y, mo, d] = dateStr.split('-').map(Number);
		const dt = new Date(Date.UTC(y, mo - 1, d));
		dt.setUTCDate(dt.getUTCDate() + n);
		return dt.toISOString().slice(0, 10);
	}
	const weekCells = $derived.by((): DayCell[] => {
		if (weekDays.length === 0) return [];
		const monday = weekDays[0].date;
		const todayDate = weekDays[weekDays.length - 1].date;
		const byDate = new Map(weekDays.map((d) => [d.date, d.setCount]));
		const fmt = new Intl.DateTimeFormat(getLocale(), { weekday: 'narrow', timeZone: 'UTC' });
		return Array.from({ length: 7 }, (_, i) => {
			const date = addDaysUTC(monday, i);
			return {
				date,
				count: byDate.get(date) ?? 0,
				initial: fmt.format(new Date(`${date}T00:00:00Z`)),
				isToday: date === todayDate,
				isFuture: date > todayDate
			};
		});
	});

	// The active chip lives in ?f= (shallow, so the loads don't rerun).
	let filter = $state<LibraryFilter>(readLibraryFilter(page.url.searchParams.get('f')));
	function setFilter(next: LibraryFilter) {
		filter = next;
		const url = new URL(page.url);
		if (next === 'all') url.searchParams.delete('f');
		else url.searchParams.set('f', next);
		replaceState(url, page.state);
	}
	const FILTER_LABELS: Record<LibraryFilter, () => string> = {
		all: m.practiceHubFilterAll,
		progress: m.practiceHubFilterProgress,
		new: m.practiceHubFilterNew,
		done: m.practiceHubFilterDone
	};

	// The grid excludes the featured video; chip counts match the grid.
	function shelf(videos: LibraryVideo[]) {
		const featured = featuredVideo(videos);
		const rest = videos.filter((v) => v !== featured);
		const counts = Object.fromEntries(
			LIBRARY_FILTERS.map((f) => [f, rest.filter((v) => matchesFilter(v, f)).length])
		) as Record<LibraryFilter, number>;
		return { featured, rest, counts };
	}
</script>

{#snippet dayRings()}
	<div class="day-rings">
		{#each weekCells as cell (cell.date)}
			<div class="day-cell">
				{#if cell.isFuture}
					<span class="future-disc" aria-hidden="true"></span>
				{:else}
					<DayRing
						setCount={cell.count}
						usual={EXCERPTS_PER_DAY}
						closed={cell.count >= EXCERPTS_PER_DAY}
						ghost={cell.isToday}
						size={34}
						label={m.practiceDayRingExcerptLabel({ count: cell.count, usual: EXCERPTS_PER_DAY })}
					/>
				{/if}
				<span class="initial" class:today={cell.isToday}>{cell.initial}</span>
			</div>
		{/each}
	</div>
{/snippet}

<main class="hub">
	<div class="header">
		<WeekRun {weeksKept} {recentWeeks} />
		{@render dayRings()}
	</div>

	{#await data.library}
		<div class="mobile-week">{@render dayRings()}</div>
		<section class="videos" aria-busy="true">
			<div class="grid">
				{#each [0, 1, 2] as i (i)}
					<div class="skeleton" aria-hidden="true">
						<div class="skeleton-thumb"><i></i></div>
						<div class="skeleton-body"><b></b><b class="short"></b></div>
					</div>
				{/each}
			</div>
		</section>
	{:then videos}
		{@const { featured, rest, counts } = shelf(videos)}
		<div class="mobile-week">
			{@render dayRings()}
			<p class="week-line">
				<b>{m.practiceHubWeeksKept({ n: weeksKept })}</b>
				{m.practiceHubWeekSummary({
					excerpts: excerptsThisWeek,
					words: weekDays.length ? wordsMovedSince(videos, weekDays[0].date, data.timezone) : 0
				})}
			</p>
		</div>

		{#if videos.length === 0}
			<p class="empty">
				{m.practiceHubEmpty()}
				<a href="/read">{m.practiceHubEmptyLink()}</a>
			</p>
		{:else}
			{#if featured}
				<ContinueCard video={featured} />
			{/if}

			{#if rest.length}
				<section class="videos" aria-label={m.practiceHubVideosLabel()}>
					<div class="videos-head">
						<h2>{m.practiceHubVideosLabel()}</h2>
						<div class="chips" role="group" aria-label={m.practiceHubFilterLabel()}>
							{#each LIBRARY_FILTERS as f (f)}
								<button
									type="button"
									class="chip"
									class:active={filter === f}
									aria-pressed={filter === f}
									onclick={() => setFilter(f)}
								>
									{FILTER_LABELS[f]()} <span class="count">{counts[f]}</span>
								</button>
							{/each}
						</div>
					</div>
					<div class="grid">
						{#each rest.filter((v) => matchesFilter(v, filter)) as video (video.textId)}
							<VideoCard {video} />
						{/each}
					</div>
				</section>
			{/if}
		{/if}
	{/await}
</main>

<style>
	.hub {
		flex: 1 1 auto;
		min-width: 0;
		display: flex;
		flex-direction: column;
		gap: 24px;
		width: 100%;
		max-width: 928px;
		margin: 0 auto;
		padding: 30px 36px 48px;
		background: var(--bg-color);
		container-type: inline-size;
	}

	.header {
		display: flex;
		align-items: center;
		justify-content: space-between;
		gap: 24px;
	}

	.day-rings {
		display: flex;
		gap: 12px;
	}

	.day-cell {
		display: flex;
		flex-direction: column;
		align-items: center;
		gap: 5px;
	}

	.future-disc {
		display: block;
		width: 34px;
		height: 34px;
		border-radius: 50%;
		background: color-mix(in srgb, var(--sub-color) 20%, var(--bg-color));
	}

	.initial {
		font-family: var(--font-mono);
		font-size: var(--text-label-sm);
		color: var(--sub-color);
	}

	.initial.today {
		color: var(--main-color);
	}

	.mobile-week {
		display: none;
	}

	.week-line {
		margin: 0;
		font-family: var(--font-mono);
		font-size: var(--text-label-sm);
		color: var(--sub-color);
	}

	.week-line b {
		font-weight: 400;
		color: var(--main-color);
	}

	.videos {
		display: flex;
		flex-direction: column;
		gap: 14px;
	}

	.videos-head {
		display: flex;
		align-items: center;
		justify-content: space-between;
		gap: 12px;
		padding-bottom: 10px;
		border-bottom: 1px solid color-mix(in srgb, var(--sub-color) 35%, transparent);
	}

	.videos-head h2 {
		margin: 0;
		font-family: var(--font-mono);
		font-size: var(--text-label-sm);
		font-weight: 400;
		letter-spacing: var(--tracking-label);
		text-transform: uppercase;
		color: var(--main-color);
	}

	.chips {
		display: flex;
		flex-wrap: wrap;
		gap: 6px;
	}

	.chip {
		padding: 4px 10px;
		border: 1px solid color-mix(in srgb, var(--sub-color) 45%, transparent);
		border-radius: var(--radius-pill);
		background: transparent;
		color: var(--sub-color);
		font-family: var(--font-mono);
		font-size: var(--text-label-sm);
		cursor: pointer;
		transition: background 150ms ease;
	}

	.chip.active {
		border-color: var(--main-color);
		background: var(--main-color);
		color: var(--bg-color);
	}

	.chip .count {
		opacity: 0.7;
	}

	.grid {
		display: grid;
		grid-template-columns: repeat(2, minmax(0, 1fr));
		gap: 16px;
	}

	/* 3 columns once the centre is wide enough (content box ≥ 820px). */
	@container (min-width: 820px) {
		.grid {
			grid-template-columns: repeat(3, minmax(0, 1fr));
		}
	}

	.skeleton {
		overflow: hidden;
		border: 1px solid color-mix(in srgb, var(--sub-color) 35%, transparent);
		border-radius: var(--radius-sm);
	}

	.skeleton-thumb {
		position: relative;
		aspect-ratio: 16 / 9;
		background: repeating-linear-gradient(
			135deg,
			color-mix(in srgb, var(--sub-color) 22%, var(--bg-color)) 0 2px,
			transparent 2px 5px
		);
	}

	.skeleton-thumb i {
		position: absolute;
		right: 0;
		bottom: 0;
		left: 0;
		height: 7px;
		background: color-mix(in srgb, var(--sub-color) 28%, var(--bg-color));
	}

	.skeleton-body {
		display: flex;
		flex-direction: column;
		gap: 8px;
		padding: 12px 14px 14px;
	}

	.skeleton-body b {
		height: 12px;
		border-radius: var(--radius-xs);
		background: color-mix(in srgb, var(--sub-color) 18%, var(--bg-color));
	}

	.skeleton-body b.short {
		width: 55%;
	}

	.empty {
		margin: 0;
		font-family: var(--font-body);
		font-style: italic;
		font-size: var(--text-body);
		color: var(--sub-color);
	}

	.empty a {
		margin-left: 0.4em;
		font-style: normal;
		font-family: var(--font-mono);
		font-size: var(--text-label-md);
		letter-spacing: var(--tracking-label);
		text-transform: uppercase;
		color: var(--main-color);
	}

	/* Mobile: rings + one summary line, stacked cards. Every direct child
	   stays flex:none so none shrinks in the fixed-height scroll container. */
	@media (max-width: 1023px) {
		.hub {
			gap: 16px;
			padding: 16px 16px calc(120px + env(safe-area-inset-bottom, 0));
		}

		.hub > :global(*) {
			flex: none;
		}

		.header {
			display: none;
		}

		.mobile-week {
			display: flex;
			flex-direction: column;
			gap: 10px;
		}

		.mobile-week .day-rings {
			justify-content: space-between;
		}

		.chip {
			padding: 4px 9px;
		}

		.videos-head {
			flex-direction: column;
			align-items: flex-start;
		}

		.grid {
			grid-template-columns: minmax(0, 1fr);
			gap: 12px;
		}
	}
</style>
