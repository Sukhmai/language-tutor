<script lang="ts">
	import { getLocale } from '$lib/paraglide/runtime.js';
	import { m } from '$lib/paraglide/messages.js';
	import RhythmChart from '$lib/practice/RhythmChart.svelte';
	import TierFlow from '$lib/practice/TierFlow.svelte';
	import PassagesInRotation from '$lib/practice/PassagesInRotation.svelte';
	import TriviaEntry from '$lib/practice/TriviaEntry.svelte';
	import WeekRun from '$lib/practice/WeekRun.svelte';
	import DayRing from '$lib/practice/DayRing.svelte';
	import TierGlyph from '$lib/practice/TierGlyph.svelte';
	import { passageColorVar } from '$lib/passageColor';
	import type { PageData } from './$types';

	let { data }: { data: PageData } = $props();

	const rhythmDayCount = $derived(data.rhythm?.days?.length ?? 0);
	const hasHistory = $derived((data.sets?.totalCount ?? 0) > 0);
	// The tier-flow section stays hidden until there is a week of data.
	const showTierFlow = $derived(rhythmDayCount >= 7);

	const usual = $derived(data.progress?.usualSetsPerDay ?? 5);
	const weeksKept = $derived(data.progress?.weekRun?.weeksKept ?? 0);
	const recentWeeks = $derived(data.progress?.weekRun?.recentWeeks ?? []);

	// Mon-Sun day rings: currentWeek.days runs Monday..today (partial week),
	// so day 0 is Monday and any day after the last entry is a not-yet-here
	// future day, shown as a flat disc with no count.
	type DayCell = { date: string; setCount: number; initial: string; isToday: boolean; isFuture: boolean };
	function addDaysUTC(dateStr: string, n: number): string {
		const [y, mo, d] = dateStr.split('-').map(Number);
		const dt = new Date(Date.UTC(y, mo - 1, d));
		dt.setUTCDate(dt.getUTCDate() + n);
		return dt.toISOString().slice(0, 10);
	}
	const weekCells = $derived.by((): DayCell[] => {
		const days = data.progress?.weekRun?.currentWeek?.days ?? [];
		if (days.length === 0) return [];
		const monday = days[0].date;
		const todayDate = days[days.length - 1].date;
		const byDate = new Map(days.map((d) => [d.date, d.setCount]));
		const fmt = new Intl.DateTimeFormat(getLocale(), { weekday: 'narrow', timeZone: 'UTC' });
		const cells: DayCell[] = [];
		for (let i = 0; i < 7; i++) {
			const date = addDaysUTC(monday, i);
			cells.push({
				date,
				setCount: byDate.get(date) ?? 0,
				initial: fmt.format(new Date(`${date}T00:00:00Z`)),
				isToday: date === todayDate,
				isFuture: date > todayDate
			});
		}
		return cells;
	});

	const todayPromotions = $derived(data.progress?.todayPromotions ?? []);
	const shownPromotions = $derived(todayPromotions.slice(0, 12));
	const extraPromotions = $derived(Math.max(todayPromotions.length - 12, 0));
	const struggling = $derived(data.progress?.struggling ?? []);
</script>

<main class="hub">
	{#if hasHistory}
		<div class="week-strip">
			<WeekRun {weeksKept} {recentWeeks} />
			<div class="day-rings">
				{#each weekCells as cell (cell.date)}
					<div class="day-cell">
						{#if cell.isFuture}
							<span class="future-disc" aria-hidden="true"></span>
						{:else}
							<DayRing
								setCount={cell.setCount}
								{usual}
								closed={cell.setCount >= usual}
								ghost={cell.isToday}
								size={34}
							/>
						{/if}
						<span class="initial" class:today={cell.isToday}>{cell.initial}</span>
					</div>
				{/each}
			</div>
		</div>

		<PassagesInRotation passages={data.passages} nextAnchorTextId={data.nextSetPreview?.anchorTextId} />

		<TriviaEntry
			lastRun={data.lastTriviaRun}
			active={data.activeTrivia}
			personalBest={data.triviaPersonalBest}
		/>

		<div class="words">
			<div class="col">
				<span class="col-head up">↑ {todayPromotions.length}</span>
				<div class="promotions">
					{#each shownPromotions as w (w.userWordId)}
						<div class="promo-item">
							<i style={`background:var(${passageColorVar(w.textId)})`}></i>
							<span class="lemma">{w.lemma}</span>
							<TierGlyph tier={w.toTier} gainedToday />
						</div>
					{/each}
				</div>
				{#if extraPromotions > 0}
					<span class="more">+{extraPromotions}</span>
				{/if}
			</div>
			<div class="col">
				<span class="col-head down">✕ {struggling.length}</span>
				<div class="struggling">
					{#each struggling as w (w.userWordId)}
						<div class="struggle-item">
							<i style={`background:var(${passageColorVar(w.textId)})`}></i>
							<span class="lemma">{w.lemma}</span>
							<span class="attempts">
								{#each w.recentAttempts as correct, i (i)}
									<i class={correct ? 'correct' : 'wrong'}></i>
								{/each}
							</span>
						</div>
					{/each}
				</div>
			</div>
		</div>

		{#if showTierFlow}
			<details class="more-history">
				<summary>{m.practiceReviewHistoryLabel()}</summary>
				<RhythmChart rhythm={data.rhythm} days={Math.min(28, Math.max(rhythmDayCount, 1))} />
				<TierFlow tierFlow={data.tierFlow} days={7} />
			</details>
		{/if}
	{:else}
		<p class="first-set">{m.practiceHubFirstSet()}</p>
	{/if}
</main>

<style>
	.hub {
		--dim: color-mix(in srgb, var(--sub-color) 35%, var(--text-color));
		--rule: color-mix(in srgb, var(--sub-color) 25%, var(--bg-color));
		flex: 1 1 auto;
		min-width: 0;
		display: flex;
		flex-direction: column;
		gap: 1.625rem;
		max-width: 58rem;
		margin: 0 auto;
		padding: 1.875rem 2.25rem 3rem;
		background: var(--bg-color);
	}

	.week-strip {
		display: flex;
		align-items: center;
		justify-content: space-between;
		gap: 1.5rem;
	}

	.day-rings {
		display: flex;
		gap: 0.75rem;
	}

	.day-cell {
		display: flex;
		flex-direction: column;
		align-items: center;
		gap: 0.3125rem;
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
		font-size: 0.59375rem;
		color: var(--sub-color);
	}

	.initial.today {
		color: var(--main-color);
	}

	.words {
		display: grid;
		grid-template-columns: minmax(0, 1.35fr) minmax(0, 1fr);
		gap: 2rem;
	}

	.col {
		display: flex;
		flex-direction: column;
		gap: 0.625rem;
		min-height: 0;
	}

	.col-head {
		font-family: var(--font-mono);
		font-size: 0.8125rem;
		font-weight: 600;
	}

	.col-head.up {
		color: var(--label-number);
	}

	.col-head.down {
		color: var(--error-color);
	}

	.promotions {
		display: grid;
		grid-template-columns: 1fr 1fr;
		gap: 0.25rem 1.125rem;
	}

	.promo-item,
	.struggle-item {
		display: flex;
		align-items: center;
		gap: 0.5rem;
		min-width: 0;
		padding: 0.25rem 0;
	}

	.struggling {
		display: flex;
		flex-direction: column;
		gap: 0.25rem;
	}

	.promo-item i:first-child,
	.struggle-item i:first-child {
		width: 7px;
		height: 7px;
		flex: none;
		border-radius: 2px;
	}

	.lemma {
		flex: 1;
		min-width: 0;
		overflow: hidden;
		font-family: var(--font-body);
		font-style: italic;
		font-size: 1rem;
		text-overflow: ellipsis;
		white-space: nowrap;
	}

	.more {
		font-family: var(--font-mono);
		font-size: 0.625rem;
		color: var(--sub-color);
	}

	.attempts {
		display: flex;
		gap: 2px;
	}

	.attempts i {
		width: 7px;
		height: 7px;
		border-radius: 1px;
	}

	.attempts i.correct {
		background: var(--label-number);
	}

	.attempts i.wrong {
		background: var(--error-color);
	}

	.more-history {
		margin-top: 0.5rem;
	}

	.more-history summary {
		cursor: pointer;
		font: 0.7rem var(--font-mono);
		text-transform: uppercase;
		letter-spacing: 0.08em;
		color: var(--sub-color);
	}

	.more-history > :global(*:not(summary)) {
		margin-top: 1rem;
	}

	.first-set {
		margin: 0;
		font-family: var(--font-display);
		font-style: italic;
		font-size: 1rem;
		color: var(--sub-color);
	}

	@media (max-width: 700px) {
		.hub {
			gap: 1.5rem;
			padding: 1.25rem 1rem calc(120px + env(safe-area-inset-bottom, 0));
		}

		.week-strip {
			flex-direction: column;
			align-items: flex-start;
			gap: 1rem;
		}

		.words {
			grid-template-columns: 1fr;
			gap: 1.25rem;
		}
	}
</style>
