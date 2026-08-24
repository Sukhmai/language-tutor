<script lang="ts">
	import { m } from '$lib/paraglide/messages.js';
	import { getLocale } from '$lib/paraglide/runtime.js';
	import type {
		GetReviewForecastResponse,
		ReviewForecastCount,
		ReviewForecastDay
	} from '$lib/gen/vocab/v1/vocab_pb';
	import { statusColorVar, statusLabel } from '$lib/wordLabels';

	let { forecast }: { forecast?: GetReviewForecastResponse } = $props();

	const strengthKeys = ['new', 'learning', 'familiar', 'strong', 'known'];
	const modeKeys = ['recognition', 'typed_recognition', 'recall'];
	const locale = getLocale();

	const days = $derived(forecast?.days ?? []);
	const totalScheduled = $derived(days.reduce((total, day) => total + day.totalCards, 0));
	const peakDay = $derived.by(() =>
		days.reduce<ReviewForecastDay | undefined>(
			(peak, day) => (!peak || day.totalCards > peak.totalCards ? day : peak),
			undefined
		)
	);
	const modeTotals = $derived(
		modeKeys
			.map((key) => ({ key, count: days.reduce((total, day) => total + countFor(day.reviewModes, key), 0) }))
			.filter((item) => item.count > 0)
	);

	const CHART_WIDTH = 760;
	const CHART_HEIGHT = 228;
	const CHART_LEFT = 26;
	const CHART_RIGHT = 12;
	const CHART_TOP = 16;
	const CHART_BOTTOM = 38;
	const PLOT_WIDTH = CHART_WIDTH - CHART_LEFT - CHART_RIGHT;
	const PLOT_HEIGHT = CHART_HEIGHT - CHART_TOP - CHART_BOTTOM;

	const maxCards = $derived(Math.max(1, ...days.map((day) => day.totalCards)));
	const slotWidth = $derived(days.length > 0 ? PLOT_WIDTH / days.length : PLOT_WIDTH);
	const barWidth = $derived(Math.max(1.5, slotWidth - (days.length > 45 ? 1.5 : 3)));

	function countFor(counts: ReviewForecastCount[], key: string): number {
		return counts.find((item) => item.key === key)?.count ?? 0;
	}

	function formatCount(value: number): string {
		return value.toLocaleString(locale);
	}

	function dateLabel(date: string): string {
		const parsed = new Date(`${date}T12:00:00Z`);
		return new Intl.DateTimeFormat(locale, {
			month: 'short',
			day: 'numeric',
			timeZone: forecast?.timezone || 'UTC'
		}).format(parsed);
	}

	function modeLabel(mode: string): string {
		if (mode === 'recognition') return m.vocabReviewTypeRecognition();
		if (mode === 'typed_recognition') return m.vocabReviewTypeTypedRecognition();
		if (mode === 'recall') return m.vocabReviewTypeRecall();
		return mode;
	}

	function modeAccent(mode: string): string {
		if (mode === 'recognition') return '--label-pos';
		if (mode === 'typed_recognition') return '--label-tense';
		return '--main-color';
	}

	function xFor(index: number): number {
		return CHART_LEFT + index * slotWidth + (slotWidth - barWidth) / 2;
	}

	function yForCards(cards: number): number {
		return CHART_TOP + PLOT_HEIGHT - (cards / maxCards) * PLOT_HEIGHT;
	}

	function heightForCards(cards: number): number {
		return (cards / maxCards) * PLOT_HEIGHT;
	}

	function offsetBefore(day: ReviewForecastDay, tierIndex: number): number {
		return strengthKeys
			.slice(0, tierIndex)
			.reduce((total, key) => total + countFor(day.strengths, key), 0);
	}

	function chartTitle(day: ReviewForecastDay): string {
		const modes = day.reviewModes
			.filter((item) => item.count > 0)
			.map((item) => `${modeLabel(item.key)}: ${formatCount(item.count)}`)
			.join(' · ');
		return `${dateLabel(day.date)} · ${formatCount(day.totalCards)} ${m.vocabForecastReviewsLabel()}${modes ? `\n${m.vocabForecastTypeLabel()}: ${modes}` : ''}`;
	}

	const labelIndices = $derived.by(() => {
		if (days.length < 2) return [0];
		return [0, Math.floor((days.length - 1) / 2), days.length - 1];
	});
</script>

<section class="forecast-card" aria-labelledby="forecast-heading">
	<div class="forecast-header">
		<div>
			<p class="eyebrow">{m.vocabForecastTitle()}</p>
			<h2 id="forecast-heading">{m.vocabForecastHorizon()}</h2>
			<p class="forecast-description">{m.vocabForecastDescription()}</p>
		</div>
		<div class="forecast-summary" aria-label={`${formatCount(totalScheduled)} ${m.vocabForecastReviewsLabel()}`}>
			<strong>{formatCount(totalScheduled)}</strong>
			<span>{m.vocabForecastReviewsLabel()}</span>
			{#if peakDay && peakDay.totalCards > 0}
				<small>{m.vocabForecastPeakLabel()} · {dateLabel(peakDay.date)} · {formatCount(peakDay.totalCards)}</small>
			{/if}
		</div>
	</div>

	{#if totalScheduled > 0}
		<div class="forecast-legend">
			<div class="legend-group">
				<span class="legend-label">{m.vocabForecastStrengthLabel()}</span>
				<div class="legend-items">
					{#each strengthKeys as tier (tier)}
						<span class="legend-item">
							<i class="legend-swatch" style={`background: var(${statusColorVar(tier)})`}></i>
							{statusLabel(tier)}
						</span>
					{/each}
				</div>
			</div>
			<div class="legend-group">
				<span class="legend-label">{m.vocabForecastTypeLabel()}</span>
				<div class="legend-items">
					{#each modeTotals as mode (mode.key)}
						<span class="legend-item mode-item">
							<i class="mode-swatch" style={`background: var(${modeAccent(mode.key)})`}></i>
							{modeLabel(mode.key)} <b>{formatCount(mode.count)}</b>
						</span>
					{/each}
				</div>
			</div>
		</div>

		<div class="chart-frame">
			<svg
				class="forecast-chart"
				viewBox={`0 0 ${CHART_WIDTH} ${CHART_HEIGHT}`}
				role="img"
				aria-label={`${formatCount(totalScheduled)} ${m.vocabForecastReviewsLabel()} ${dateLabel(days[0].date)}–${dateLabel(days[days.length - 1].date)}`}
			>
				<line class="axis-line" x1={CHART_LEFT} x2={CHART_WIDTH - CHART_RIGHT} y1={CHART_TOP + PLOT_HEIGHT} y2={CHART_TOP + PLOT_HEIGHT} />
				<line
					class="today-marker"
					x1={xFor(0) + barWidth / 2}
					x2={xFor(0) + barWidth / 2}
					y1={CHART_TOP}
					y2={CHART_TOP + PLOT_HEIGHT}
				/>
				<text class="today-label" x={xFor(0) + barWidth / 2 + 4} y={CHART_TOP + 7}>{m.vocabForecastToday()}</text>
				{#each [0, 0.5, 1] as tick (tick)}
					<line
						class="grid-line"
						x1={CHART_LEFT}
						x2={CHART_WIDTH - CHART_RIGHT}
						y1={yForCards(maxCards * tick)}
						y2={yForCards(maxCards * tick)}
					/>
					<text class="y-label" x="0" y={yForCards(maxCards * tick) + 3}>{formatCount(Math.round(maxCards * tick))}</text>
				{/each}

				{#each days as day, index (day.date)}
					<g class="forecast-day">
						<title>{chartTitle(day)}</title>
						{#each strengthKeys as tier, tierIndex (tier)}
							{@const cards = countFor(day.strengths, tier)}
							{@const offset = offsetBefore(day, tierIndex)}
							{#if cards > 0}
								<rect
									x={xFor(index)}
									y={yForCards(offset + cards)}
									width={barWidth}
									height={heightForCards(cards)}
									style={`fill: var(${statusColorVar(tier)})`}
								/>
							{/if}
						{/each}
					</g>
				{/each}

				{#each labelIndices as index (index)}
					<text class="x-label" x={xFor(index) + barWidth / 2} y={CHART_HEIGHT - 10} text-anchor="middle">
						{dateLabel(days[index].date)}
					</text>
				{/each}
			</svg>
		</div>
	{:else}
		<p class="forecast-empty">{m.vocabForecastNoReviews()}</p>
	{/if}
</section>

<style>
	.forecast-card {
		position: relative;
		margin-top: 1.5rem;
		padding: clamp(1.25rem, 3vw, 2rem);
		border: 1px solid color-mix(in srgb, var(--sub-color) 58%, transparent);
		background: color-mix(in srgb, var(--sub-alt-color) 72%, var(--bg-color));
		box-shadow: 0 1.25rem 3rem color-mix(in srgb, var(--bg-color) 55%, transparent);
		overflow: hidden;
	}

	.forecast-card::before {
		position: absolute;
		top: 0;
		left: 0;
		width: 7rem;
		height: 0.25rem;
		background: var(--sub-color);
		content: '';
	}

	.forecast-header {
		display: flex;
		align-items: flex-start;
		justify-content: space-between;
		gap: 1.5rem;
	}

	.eyebrow,
	.legend-label,
	.forecast-summary span,
	.forecast-summary small,
	.y-label,
	.x-label {
		font-family: var(--font-mono);
		font-size: 0.625rem;
		letter-spacing: 0.08em;
		text-transform: uppercase;
	}

	.eyebrow {
		margin: 0;
		color: var(--sub-color);
	}

	h2 {
		margin: 0.5rem 0 0;
		font-family: var(--font-display);
		font-size: clamp(1.35rem, 2.5vw, 2rem);
		font-weight: 400;
		letter-spacing: -0.04em;
		line-height: 1.08;
		color: var(--text-color);
	}

	.forecast-description {
		max-width: 34rem;
		margin: 0.65rem 0 0;
		font-size: 0.9rem;
		line-height: 1.5;
		color: color-mix(in srgb, var(--text-color) 72%, var(--bg-color));
	}

	.forecast-summary {
		display: flex;
		min-width: 8rem;
		flex-direction: column;
		align-items: flex-end;
		gap: 0.2rem;
		padding-top: 0.2rem;
		text-align: right;
	}

	.forecast-summary strong {
		font-family: var(--font-display);
		font-size: 2.25rem;
		font-weight: 400;
		line-height: 0.9;
		color: var(--main-color);
	}

	.forecast-summary span,
	.forecast-summary small,
	.legend-label,
	.y-label,
	.x-label {
		color: var(--sub-color);
	}

	.forecast-summary small {
		margin-top: 0.45rem;
		font-size: 0.55rem;
		letter-spacing: 0.04em;
		line-height: 1.4;
		text-transform: none;
	}

	.forecast-legend {
		display: flex;
		flex-wrap: wrap;
		gap: 1.15rem 2rem;
		margin-top: 1.75rem;
		padding: 0.9rem 0;
		border-top: 1px solid color-mix(in srgb, var(--sub-color) 22%, transparent);
		border-bottom: 1px solid color-mix(in srgb, var(--sub-color) 22%, transparent);
	}

	.legend-group {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		gap: 0.65rem;
	}

	.legend-items {
		display: flex;
		flex-wrap: wrap;
		gap: 0.7rem 0.9rem;
	}

	.legend-item {
		display: inline-flex;
		align-items: center;
		gap: 0.35rem;
		font-size: 0.75rem;
		color: color-mix(in srgb, var(--text-color) 78%, var(--bg-color));
		white-space: nowrap;
	}

	.legend-swatch,
	.mode-swatch {
		display: inline-block;
		width: 0.45rem;
		height: 0.45rem;
		border-radius: 50%;
	}

	.mode-swatch {
		width: 0.35rem;
		height: 0.35rem;
	}

	.mode-item b {
		font-family: var(--font-mono);
		font-size: 0.625rem;
		font-weight: 400;
		color: var(--sub-color);
	}

	.chart-frame {
		margin: 1.25rem -0.25rem -0.15rem;
	}

	.forecast-chart {
		display: block;
		width: 100%;
		height: auto;
		min-height: 12rem;
		overflow: visible;
	}

	.grid-line {
		stroke: color-mix(in srgb, var(--sub-color) 20%, transparent);
		stroke-width: 1;
		vector-effect: non-scaling-stroke;
	}

	.axis-line {
		stroke: color-mix(in srgb, var(--sub-color) 45%, transparent);
		stroke-width: 1;
		vector-effect: non-scaling-stroke;
	}

	.today-marker {
		stroke: var(--main-color);
		stroke-dasharray: 2 3;
		stroke-width: 1;
		vector-effect: non-scaling-stroke;
	}

	.today-label {
		fill: var(--main-color);
		font-family: var(--font-mono);
		font-size: 8px;
		letter-spacing: 0.04em;
		text-transform: uppercase;
	}

	.y-label,
	.x-label {
		font-size: 8px;
		letter-spacing: 0.04em;
	}

	.forecast-day rect {
		opacity: 0.88;
		transition: opacity 120ms ease-out;
	}

	.forecast-day:hover rect,
	.forecast-day:focus-within rect {
		opacity: 1;
	}

	.forecast-empty {
		max-width: 30rem;
		margin: 1.75rem 0 0;
		font-size: 0.9rem;
		line-height: 1.55;
		color: color-mix(in srgb, var(--text-color) 72%, var(--bg-color));
	}

	@media (max-width: 620px) {
		.forecast-header {
			flex-direction: column;
		}

		.forecast-summary {
			align-items: flex-start;
			text-align: left;
		}

		.forecast-legend {
			gap: 1rem;
		}

		.legend-group {
			align-items: flex-start;
			flex-direction: column;
			gap: 0.45rem;
		}
	}

	@media (prefers-reduced-motion: reduce) {
		.forecast-day rect {
			transition: none;
		}
	}
</style>
