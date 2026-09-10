<script lang="ts">
	import { getLocale } from '$lib/paraglide/runtime.js';
	import { m } from '$lib/paraglide/messages.js';
	import type { GetPracticeRhythmResponse } from '$lib/gen/vocab/v1/vocab_pb';

	// One block per set, one column per calendar day. Gaps render as gaps --
	// no streak count, no "best run", no colour penalty for an empty day.
	let {
		rhythm,
		days = 28,
		blockHeight = 16,
		chartHeight = 84
	}: {
		rhythm: GetPracticeRhythmResponse | undefined;
		days?: number;
		blockHeight?: number;
		chartHeight?: number;
	} = $props();

	const allDays = $derived(rhythm?.days ?? []);
	const shown = $derived(allDays.slice(-days));

	const dateFmt = new Intl.DateTimeFormat(getLocale(), { day: 'numeric', month: 'short' });
	function label(date: string): string {
		return date === '' ? '' : dateFmt.format(new Date(`${date}T00:00:00`));
	}
	const startLabel = $derived(shown.length ? label(shown[0].date) : '');
	const lastIndex = $derived(shown.length - 1);

	function title(d: { date: string; setCount: number; wordCount: number }): string {
		return m.practiceRhythmDayTitle({
			date: label(d.date),
			sets: d.setCount,
			words: d.wordCount
		});
	}
</script>

<section class="rhythm">
	<div class="section-head">
		<p class="section-eyebrow">{m.practiceRhythmTitle({ days })}</p>
		<span class="note">{m.practiceRhythmLegend()}</span>
	</div>
	<div class="frame">
		<div class="bars" style={`height:${chartHeight}px`}>
			{#each shown as d, i (d.date)}
				<span class="col" class:today={i === lastIndex} title={title(d)}>
					{#each Array(d.setCount) as _, b (b)}
						<span class="block" style={`height:${blockHeight}px`}></span>
					{/each}
				</span>
			{/each}
		</div>
		<div class="axis">
			<span>{startLabel}</span>
			<span class="today-label">{m.practiceRhythmToday()}</span>
		</div>
	</div>
</section>

<style>
	.rhythm {
		display: flex;
		flex-direction: column;
		gap: 0.75rem;
	}

	.section-head {
		display: flex;
		align-items: baseline;
		justify-content: space-between;
		gap: 1rem;
	}

	.section-eyebrow {
		margin: 0;
		font-family: var(--font-mono);
		font-size: 0.625rem;
		letter-spacing: 0.14em;
		text-transform: uppercase;
		color: var(--sub-color);
	}

	.note {
		font-family: var(--font-mono);
		font-size: 0.5rem;
		letter-spacing: 0.06em;
		text-transform: uppercase;
		color: var(--dim);
	}

	.frame {
		display: flex;
		flex-direction: column;
		gap: 0.5rem;
		padding: 1rem 1.125rem 0.75rem;
		border: 1px solid color-mix(in srgb, var(--sub-color) 40%, transparent);
		background: color-mix(in srgb, var(--sub-alt-color) 60%, var(--bg-color));
	}

	.bars {
		display: flex;
		align-items: flex-end;
		gap: 2px;
		overflow: hidden;
	}

	.col {
		flex: 1;
		height: 100%;
		display: flex;
		flex-direction: column;
		justify-content: flex-end;
		gap: 2px;
		min-width: 0;
		overflow: hidden;
	}

	.block {
		flex: 0 0 auto;
		background: color-mix(in srgb, var(--main-color) 30%, transparent);
	}

	.col.today .block {
		background: var(--main-color);
	}

	.axis {
		display: flex;
		align-items: center;
		justify-content: space-between;
		gap: 1rem;
		padding-top: 0.5rem;
		border-top: 1px solid color-mix(in srgb, var(--sub-color) 25%, transparent);
		font-family: var(--font-mono);
		font-size: 0.5rem;
		letter-spacing: 0.06em;
		text-transform: uppercase;
		color: var(--sub-color);
	}

	.today-label {
		color: var(--main-color);
	}

	@media (max-width: 700px) {
		/* All 28 columns stay in the DOM (no hydration mismatch); show only the
		   last 14 so bars stay legible on a phone. nth-last-child is
		   count-agnostic, so a <14-day-old account still shows all its days. */
		.col:nth-last-child(n + 15) {
			display: none;
		}

		.frame {
			padding: 0.75rem 0.75rem 0.625rem;
		}

		.bars {
			gap: 1px;
		}

		/* startLabel is derived from shown[0] (up to 28d ago) and no longer
		   matches what's visible; hide it but keep its slot so "today" stays
		   right-aligned. */
		.axis span:first-child {
			visibility: hidden;
		}
	}
</style>
