<script lang="ts">
	import { m } from '$lib/paraglide/messages.js';
	import { APP_NAME } from '$lib/brand';
	import { getLocale } from '$lib/paraglide/runtime.js';
	import { defaultInputLanguage } from '$lib/languages';
	import type { VocabStats } from '$lib/gen/vocab/v1/vocab_pb';
	import type { PageData } from './$types';

	let { data }: { data: PageData } = $props();

	const stats = $derived(data.stats as VocabStats | undefined);
	const locale = getLocale();

	const markers = $derived.by(() =>
		[...(stats?.cefrMarkers ?? [])].sort((a, b) => a.wordCount - b.wordCount)
	);
	const effectiveWords = $derived(Math.max(0, stats?.effectiveKnownWords ?? 0));

	const currentMarkerIndex = $derived.by(() => {
		let index = -1;
		for (let i = 0; i < markers.length; i += 1) {
			if (effectiveWords >= markers[i].wordCount) index = i;
		}
		return index;
	});
	const firstMarker = $derived(markers[0]);
	const lastMarker = $derived(markers[markers.length - 1]);
	const currentLevel = $derived.by(() => {
		if (currentMarkerIndex >= 0) return markers[currentMarkerIndex]?.level ?? '—';
		return firstMarker ? m.vocabPreLevel({ level: firstMarker.level }) : '—';
	});
	const nextMarker = $derived(markers[currentMarkerIndex + 1]);
	const previousThreshold = $derived(
		currentMarkerIndex >= 0 ? (markers[currentMarkerIndex]?.wordCount ?? 0) : 0
	);
	const progressToNext = $derived.by(() => {
		if (!nextMarker) return 100;
		const span = nextMarker.wordCount - previousThreshold;
		if (span <= 0) return 0;
		return Math.round(Math.min(Math.max((effectiveWords - previousThreshold) / span, 0), 1) * 100);
	});
	const progressNote = $derived.by(() => {
		if (!nextMarker) return m.vocabTopLevelReached();
		return m.vocabWordsToLevel({
			count: formatCount(Math.max(nextMarker.wordCount - effectiveWords, 0)),
			level: nextMarker.level
		});
	});

	function formatCount(value: number): string {
		return Math.round(value).toLocaleString(locale);
	}

	// One decimal while the number is small enough for tenths to matter.
	function formatHours(seconds: number): string {
		const hours = Math.max(0, seconds) / 3600;
		return hours.toLocaleString(locale, { maximumFractionDigits: hours < 10 ? 1 : 0 });
	}

	const videoSeconds = $derived(stats?.videoSeconds ?? 0);
	const practiceSeconds = $derived(stats?.practiceSeconds ?? 0);

	function positionForWords(value: number, last: number): number {
		if (last <= 0) return 0;
		return Math.min(Math.max(value / last, 0), 1) * 100;
	}

	const trackProgress = $derived.by(() => {
		if (!lastMarker) return 0;
		return positionForWords(effectiveWords, lastMarker.wordCount);
	});

	const trend = $derived(stats?.effectiveVocabHistory ?? []);
	const TREND_W = 640;
	const TREND_H = 220;
	const TREND_LEFT = 38;
	const TREND_RIGHT = 10;
	const TREND_TOP = 12;
	const TREND_BOTTOM = 28;
	const trendStart = $derived(trend[0]);
	const trendEnd = $derived(trend[trend.length - 1]);
	const trendDateFormatter = new Intl.DateTimeFormat(locale, { month: 'short', year: 'numeric' });
	const trendStartLabel = $derived(trendStart ? trendDateFormatter.format(new Date(`${trendStart.date}T00:00:00Z`)) : '');
	const trendEndLabel = $derived(trendEnd ? trendDateFormatter.format(new Date(`${trendEnd.date}T00:00:00Z`)) : '');
	const trendScaleMax = $derived.by(() => {
		const largest = Math.max(0, ...trend.map((point) => point.effectiveKnownWords));
		return Math.max(1, Math.ceil(largest));
	});
	const trendLatest = $derived(trendEnd?.effectiveKnownWords ?? 0);

	function trendY(value: number): number {
		return TREND_H - TREND_BOTTOM - Math.min(Math.max(value / trendScaleMax, 0), 1) * (TREND_H - TREND_TOP - TREND_BOTTOM);
	}

	const trendPolyline = $derived.by(() => {
		if (trend.length < 2) return '';
		const start = Date.parse(`${trend[0].date}T00:00:00Z`);
		const end = Date.parse(`${trend[trend.length - 1].date}T00:00:00Z`);
		const span = Math.max(end - start, 1);
		return trend
			.map((point) => {
				const x = TREND_LEFT + ((Date.parse(`${point.date}T00:00:00Z`) - start) / span) * (TREND_W - TREND_LEFT - TREND_RIGHT);
				return `${x},${trendY(point.effectiveKnownWords)}`;
			})
			.join(' ');
	});
	const trendArea = $derived(
		trendPolyline === ''
			? ''
			: `${trendPolyline} ${TREND_W - TREND_RIGHT},${TREND_H - TREND_BOTTOM} ${TREND_LEFT},${TREND_H - TREND_BOTTOM}`
	);
</script>

<svelte:head>
	<title>{m.vocabEyebrow()} · {APP_NAME}</title>
</svelte:head>

<main class="dashboard">

	<section class="level-card" aria-labelledby="level-heading">
		<div class="level-heading-row">
			<div>
				<p class="eyebrow">{m.vocabLevelEstimateLabel()}</p>
				<div class="level-readout">
					<h2 id="level-heading">{currentLevel}</h2>
				</div>
			</div>
			<div class="estimate-actions">
				<div class="count-row">
					<div class="effective-count">
						<strong>{formatHours(videoSeconds + practiceSeconds)}</strong>
						<span>{m.vocabStudyHoursLabel()}</span>
						<small>
							{m.vocabStudyHoursBreakdown({
								video: formatHours(videoSeconds),
								practice: formatHours(practiceSeconds)
							})}
						</small>
					</div>
					<div class="effective-count">
						<strong>{formatCount(effectiveWords)}</strong>
						<span>{m.vocabEffectiveWordsLabel()}</span>
					</div>
				</div>
				<a href="/assessment" class="assessment-action">
					<span>{stats?.hasAbility ? m.vocabAssessmentUpdate() : m.vocabAssessmentStart()}</span>
					<small>{m.vocabAssessmentDuration()}</small>
				</a>
			</div>
		</div>

		{#if markers.length > 0}
			<div
				class="level-track"
				role="img"
				aria-label={`${currentLevel} · ${m.vocabLevelBasedOn({ count: formatCount(effectiveWords) })}`}
			>
				<span class="track-base" aria-hidden="true"></span>
				<span class="track-progress" style={`width: ${trackProgress}%`} aria-hidden="true"></span>
				{#each markers as marker, index (marker.level)}
					<span
						class="level-marker"
						class:first={index === 0}
						class:last={index === markers.length - 1}
						class:passed={effectiveWords >= marker.wordCount}
						class:current={marker.level === currentLevel}
						style={`--marker-position: ${positionForWords(marker.wordCount, lastMarker?.wordCount ?? 1)}%`}
					>
						<span class="marker-dot" aria-hidden="true"></span>
						<span class="marker-level">{marker.level}</span>
						<span class="marker-count">{formatCount(marker.wordCount)}</span>
					</span>
				{/each}
			</div>

			<div class="progress-summary">
				<span>{nextMarker ? m.vocabProgressToLabel({ level: nextMarker.level }) : m.vocabLevelEstimateLabel()}</span>
				<strong>{progressToNext}%</strong>
			</div>
			<div class="progress-bar" aria-hidden="true">
				<span style={`width: ${progressToNext}%`}></span>
			</div>
			<p class="progress-note">{progressNote}</p>
		{/if}

		<p class="method-note"><span aria-hidden="true">↳</span> {m.vocabLevelMethod()}</p>
	</section>

	<section class="mastery-card" aria-labelledby="mastery-heading">
		<header class="mastery-card-header">
			<p class="eyebrow" id="mastery-heading">{m.vocabEffectiveWordsLabel()}</p>
			{#if trendEnd}
				<span class="mastery-latest"><strong>{formatCount(trendLatest)}</strong><span>{trendEndLabel}</span></span>
			{/if}
		</header>

		{#if trendPolyline}
			<div
				class="mastery-chart"
				role="img"
				aria-label={`${m.vocabEffectiveWordsLabel()}: ${trendStartLabel} to ${trendEndLabel}`}
			>
				<svg viewBox={`0 0 ${TREND_W} ${TREND_H}`} preserveAspectRatio="none" aria-hidden="true">
					{#each [trendScaleMax, trendScaleMax / 2, 0] as value (value)}
						<line x1={TREND_LEFT} y1={trendY(value)} x2={TREND_W - TREND_RIGHT} y2={trendY(value)} class="trend-grid" />
						<text x="0" y={trendY(value) + 3} class="trend-axis-label">{formatCount(value)}</text>
					{/each}
					<polyline points={trendArea} class="trend-area" />
					<polyline points={trendPolyline} class="trend-line" />
					<circle cx={TREND_W - TREND_RIGHT} cy={trendY(trendEnd?.effectiveKnownWords ?? 0)} r="3.5" class="trend-endpoint" />
					<text x={TREND_LEFT} y={TREND_H - 5} text-anchor="start" class="trend-axis-label">{trendStartLabel}</text>
					<text x={TREND_W - TREND_RIGHT} y={TREND_H - 5} text-anchor="end" class="trend-axis-label">{trendEndLabel}</text>
				</svg>
			</div>
		{:else}
			<p class="mastery-empty">{m.vocabMasteryTrendEmpty()}</p>
		{/if}
	</section>

</main>

<style>
	.dashboard {
		width: 100%;
		max-width: 58rem;
		flex: 1 1 auto;
		min-width: 0;
		margin: 0 auto;
		padding: clamp(2rem, 5vw, 4rem) clamp(1.25rem, 4vw, 3.5rem) 5rem;
	}

	/* Clear the mobile BottomSheet's peek (the layout no longer reserves it). */
	@media (max-width: 700px) {
		.dashboard {
			padding-bottom: calc(120px + env(safe-area-inset-bottom, 0));
		}
	}

	.intro {
		padding-bottom: 2rem;
		border-bottom: 1px solid color-mix(in srgb, var(--sub-color) 38%, transparent);
	}

	.eyebrow {
		margin: 0;
		font-family: var(--font-mono);
		font-size: 0.625rem;
		letter-spacing: 0.14em;
		line-height: 1.4;
		text-transform: uppercase;
		color: var(--sub-color);
	}

	.title-row {
		display: flex;
		align-items: baseline;
		justify-content: space-between;
		gap: 1rem;
		margin-top: 0.5rem;
	}

	h1,
	h2,
	p {
		margin-top: 0;
	}

	h1 {
		margin-bottom: 0;
		font-family: var(--font-display);
		font-size: clamp(2rem, 4vw, 3.25rem);
		font-weight: 400;
		letter-spacing: -0.045em;
		line-height: 1;
		color: var(--text-color);
	}

	.language-mark {
		font-family: var(--font-mono);
		font-size: 0.625rem;
		letter-spacing: 0.12em;
		color: var(--main-color);
		white-space: nowrap;
	}

	.lede {
		max-width: 38rem;
		margin: 1rem 0 0;
		font-size: 1rem;
		line-height: 1.65;
		color: color-mix(in srgb, var(--text-color) 76%, var(--bg-color));
	}

	.level-card {
		border: 1px solid color-mix(in srgb, var(--sub-color) 58%, transparent);
		background: color-mix(in srgb, var(--sub-alt-color) 72%, var(--bg-color));
		box-shadow: 0 1.25rem 3rem color-mix(in srgb, var(--bg-color) 55%, transparent);
	}

	.level-card {
		position: relative;
		margin-top: 2rem;
		padding: clamp(1.25rem, 3vw, 2rem);
		overflow: hidden;
	}

	.level-card::before {
		position: absolute;
		top: 0;
		left: 0;
		width: 5rem;
		height: 0.25rem;
		background: var(--main-color);
		content: '';
	}

	.level-heading-row {
		display: flex;
		align-items: flex-start;
		justify-content: space-between;
		gap: 1rem;
	}

	.estimate-actions {
		display: flex;
		max-width: 18rem;
		flex-direction: column;
		align-items: flex-end;
		gap: 0.9rem;
	}

	.assessment-action {
		display: flex;
		align-items: flex-end;
		flex-direction: column;
		gap: 0.18rem;
		padding: 0.55rem 0.7rem;
		border: 1px solid color-mix(in srgb, var(--main-color) 58%, transparent);
		border-radius: 4px;
		color: var(--text-color);
		text-align: right;
		text-decoration: none;
	}

	.assessment-action:hover,
	.assessment-action:focus-visible {
		border-color: var(--main-color);
		background: color-mix(in srgb, var(--main-color) 8%, transparent);
	}

	.assessment-action:focus-visible {
		outline: 2px solid var(--main-color);
		outline-offset: 2px;
	}

	.assessment-action > span {
		font-family: var(--font-body);
		font-size: 0.875rem;
	}

	.assessment-action small {
		color: var(--sub-color);
		font: 0.5625rem/1.4 var(--font-mono);
	}

	.level-readout {
		display: flex;
		align-items: baseline;
		gap: 0.875rem;
		margin-top: 0.45rem;
	}

	.level-readout h2 {
		margin-bottom: 0;
		font-family: var(--font-display);
		font-size: clamp(3.25rem, 8vw, 5.75rem);
		font-weight: 400;
		letter-spacing: -0.08em;
		line-height: 0.9;
		color: var(--main-color);
	}

	.level-readout p,
	.effective-count span {
		margin: 0;
		font-family: var(--font-mono);
		font-size: 0.625rem;
		letter-spacing: 0.05em;
		line-height: 1.45;
		text-transform: uppercase;
		color: var(--sub-color);
	}

	.effective-count {
		display: flex;
		flex-direction: column;
		align-items: flex-end;
		gap: 0.25rem;
		padding-top: 0.25rem;
		text-align: right;
	}

	.effective-count small {
		color: var(--sub-color);
		font: 0.5625rem/1.4 var(--font-mono);
	}

	.count-row {
		display: flex;
		align-items: flex-start;
		gap: 1.75rem;
	}

	.effective-count strong {
		font-family: var(--font-display);
		font-size: 1.75rem;
		font-weight: 400;
		line-height: 1;
		color: var(--text-color);
	}

	.level-track {
		position: relative;
		height: 5.75rem;
		margin: 2.5rem 0 0.5rem;
	}

	.track-base,
	.track-progress {
		position: absolute;
		top: 0.375rem;
		left: 0;
		height: 1px;
	}

	.track-base {
		width: 100%;
		background: color-mix(in srgb, var(--sub-color) 42%, transparent);
	}

	.track-progress {
		background: var(--main-color);
		box-shadow: 0 0 0.75rem color-mix(in srgb, var(--main-color) 58%, transparent);
		transition: width 500ms ease-out;
	}

	.level-marker {
		position: absolute;
		top: 0;
		left: var(--marker-position);
		display: flex;
		width: 4.5rem;
		align-items: center;
		flex-direction: column;
		transform: translateX(-50%);
		text-align: center;
	}

	.marker-dot {
		display: block;
		width: 0.75rem;
		height: 0.75rem;
		border: 1px solid var(--sub-color);
		border-radius: 50%;
		background: var(--sub-alt-color);
	}

	.level-marker.passed .marker-dot,
	.level-marker.current .marker-dot {
		border-color: var(--main-color);
		background: var(--main-color);
	}

	.level-marker.current .marker-dot {
		box-shadow: 0 0 0 0.25rem color-mix(in srgb, var(--main-color) 18%, transparent);
	}

	.marker-level {
		margin-top: 0.7rem;
		font-family: var(--font-mono);
		font-size: 0.7rem;
		font-weight: 600;
		letter-spacing: 0.08em;
		color: color-mix(in srgb, var(--text-color) 62%, var(--bg-color));
	}

	.level-marker.current .marker-level {
		color: var(--main-color);
	}

	.marker-count {
		margin-top: 0.2rem;
		font-family: var(--font-mono);
		font-size: 0.5625rem;
		color: color-mix(in srgb, var(--sub-color) 78%, var(--bg-color));
	}

	.progress-summary {
		display: flex;
		align-items: baseline;
		justify-content: space-between;
		gap: 1rem;
		font-family: var(--font-mono);
		font-size: 0.625rem;
		letter-spacing: 0.08em;
		text-transform: uppercase;
		color: var(--sub-color);
	}

	.progress-summary strong {
		color: var(--main-color);
	}

	.progress-bar {
		height: 0.25rem;
		margin-top: 0.55rem;
		background: color-mix(in srgb, var(--sub-color) 18%, transparent);
	}

	.progress-bar span {
		display: block;
		height: 100%;
		background: var(--main-color);
		transition: width 500ms ease-out;
	}

	.progress-note {
		margin: 0.65rem 0 0;
		font-size: 0.875rem;
		color: color-mix(in srgb, var(--text-color) 72%, var(--bg-color));
	}

	.method-note {
		margin: 1.25rem 0 0;
		padding-top: 0.9rem;
		border-top: 1px solid color-mix(in srgb, var(--sub-color) 24%, transparent);
		font-size: 0.75rem;
		line-height: 1.5;
		color: var(--sub-color);
	}

	.method-note span {
		margin-right: 0.25rem;
		color: var(--main-color);
	}

	.mastery-card {
		margin-top: 1.25rem;
		padding: clamp(1.25rem, 3vw, 2rem);
		border: 1px solid color-mix(in srgb, var(--sub-color) 58%, transparent);
		background: color-mix(in srgb, var(--sub-alt-color) 72%, var(--bg-color));
		box-shadow: 0 1.25rem 3rem color-mix(in srgb, var(--bg-color) 55%, transparent);
	}

	.mastery-card-header {
		display: flex;
		align-items: flex-start;
		justify-content: space-between;
		gap: 1rem;
	}

	.mastery-latest {
		display: flex;
		align-items: flex-end;
		flex-direction: column;
		gap: 0.2rem;
		font-family: var(--font-mono);
		font-size: 0.5625rem;
		letter-spacing: 0.06em;
		color: var(--sub-color);
	}

	.mastery-latest strong {
		font-family: var(--font-display);
		font-size: 2rem;
		font-weight: 400;
		letter-spacing: -0.05em;
		line-height: 0.9;
		color: var(--main-color);
	}

	.mastery-chart {
		height: clamp(11rem, 26vw, 14rem);
		margin-top: 1.5rem;
	}

	.mastery-chart svg {
		display: block;
		width: 100%;
		height: 100%;
		overflow: visible;
	}

	.trend-grid {
		stroke: color-mix(in srgb, var(--sub-color) 24%, transparent);
		stroke-width: 1;
	}

	.trend-axis-label {
		fill: var(--sub-color);
		font-family: var(--font-mono);
		font-size: 10px;
	}

	.trend-area {
		fill: color-mix(in srgb, var(--main-color) 12%, transparent);
		stroke: none;
	}

	.trend-line {
		fill: none;
		stroke: var(--main-color);
		stroke-width: 2;
		stroke-linecap: round;
		stroke-linejoin: round;
	}

	.trend-endpoint {
		fill: var(--main-color);
		stroke: var(--sub-alt-color);
		stroke-width: 2;
	}

	.mastery-empty {
		margin: 0.8rem 0 0;
		font-size: 0.75rem;
		line-height: 1.5;
		color: var(--sub-color);
	}

	@media (max-width: 560px) {
		.title-row,
		.level-heading-row {
			align-items: flex-start;
			flex-direction: column;
		}

		.language-mark {
			order: -1;
		}

		.effective-count {
			align-items: flex-start;
			text-align: left;
		}

		.estimate-actions {
			width: 100%;
			max-width: none;
			align-items: flex-start;
		}

		.assessment-action {
			width: 100%;
			align-items: flex-start;
			text-align: left;
		}

		.level-readout {
			align-items: flex-start;
			flex-direction: column;
			gap: 0.55rem;
		}

		.level-track {
			display: none;
		}

		.progress-summary {
			margin-top: 2rem;
		}

	}

	@media (prefers-reduced-motion: reduce) {
		.track-progress,
		.progress-bar span {
			transition: none;
		}
	}
</style>
