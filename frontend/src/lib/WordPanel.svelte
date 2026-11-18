<script lang="ts">
	import { getLocale } from '$lib/paraglide/runtime.js';
	import { m } from '$lib/paraglide/messages.js';
	import AppNav from '$lib/AppNav.svelte';
	import StudySettings from '$lib/StudySettings.svelte';
	import { ReviewMode } from '$lib/gen/vocab/v1/vocab_pb';
	import type { MasteryTier, ReviewEvent, UserWord } from '$lib/gen/vocab/v1/vocab_pb';
	import { masteryEventKind } from '$lib/masteryEvent';
	import { statusColorVar, statusLabel } from '$lib/wordLabels';

	let {
		word = undefined,
		history = [],
		reviewCount = 0,
		correctCount = 0,
		contextCount = 0,
		tiers = [],
		hasAccount = false,
		inSheet = false,
		embedded = false,
		highlightIndex = -1,
		lastPointTone = undefined
	}: {
		word?: UserWord;
		history?: ReviewEvent[];
		reviewCount?: number;
		correctCount?: number;
		contextCount?: number;
		tiers?: MasteryTier[];
		hasAccount?: boolean;
		// Rendered inside the shared mobile BottomSheet: drop the sticky
		// full-height column shell and let the sheet body own scrolling. The
		// non-sheet instance hides itself at the mobile breakpoint.
		inSheet?: boolean;
		// Hosted inside another surface (the Word Storm recap sheet): shed the
		// sticky column shell, rail and settings at every width.
		embedded?: boolean;
		// Index into `history` (newest-first) of the event to mark, e.g. the one
		// a practice run just wrote. -1 marks nothing.
		highlightIndex?: number;
		// Adds a dot on the chart's last point: that run's answer was right/wrong.
		lastPointTone?: 'ok' | 'miss';
	} = $props();

	const tierColor = $derived(`var(${statusColorVar(word?.status)})`);
	const masteryScore = $derived(word?.masteryScore ?? 0);

	const dateFormatter = new Intl.DateTimeFormat(getLocale(), { dateStyle: 'medium' });
	function reviewTypeLabel(mode: ReviewMode, skill = '', source = ''): string {
		switch (masteryEventKind(skill, source, mode)) {
			case 'production':
				return m.vocabReviewTypeProduction();
			case 'recognition':
				return m.vocabReviewTypeRecognition();
			case 'typed_recognition':
				return m.vocabReviewTypeTypedRecognition();
			case 'recall':
				return m.vocabReviewTypeRecall();
			case 'storm':
				return m.vocabReviewTypeStorm();
			default:
				return m.vocabReviewTypeOther();
		}
	}

	const correctPercent = $derived(
		reviewCount > 0 ? `${Math.round((correctCount / reviewCount) * 100)}%` : '—'
	);

	// The next band above the word's current score, for the chart's guide line.
	// Read from the server's copy of review.MasteryTiers rather than a hardcoded
	// frontend table, which would be a fourth place for the cutoffs to drift.
	const nextTier = $derived(
		[...tiers].sort((a, b) => a.min - b.min).find((t) => t.min > masteryScore)
	);

	// history arrives newest-first (the log's reading order); the chart reads
	// oldest-to-newest. Events written before mastery_after existed are dropped
	// rather than plotted as a fabricated zero.
	const points = $derived(
		[...history].reverse().filter((e) => e.hasMasteryAfter).map((e) => e.masteryAfter)
	);

	const CHART_W = 280;
	const CHART_H = 80;
	const CHART_PAD = 10;

	function yFor(score: number): number {
		return CHART_H - CHART_PAD - score * (CHART_H - CHART_PAD * 2);
	}

	const polyline = $derived.by(() => {
		if (points.length < 2) return '';
		const step = (CHART_W - CHART_PAD * 2) / (points.length - 1);
		return points.map((p, i) => `${CHART_PAD + i * step},${yFor(p)}`).join(' ');
	});
	const areaPoints = $derived(
		polyline === ''
			? ''
			: `${polyline} ${CHART_W - CHART_PAD},${CHART_H} ${CHART_PAD},${CHART_H}`
	);

	function deltaFor(index: number): string {
		const event = history[index];
		const previous = history[index + 1]; // newest-first, so +1 is older
		if (!event?.hasMasteryAfter || !previous?.hasMasteryAfter) return '';
		const delta = event.masteryAfter - previous.masteryAfter;
		const sign = delta > 0 ? '+' : delta < 0 ? '−' : '';
		return `${sign}${Math.abs(delta).toFixed(2)}`;
	}
</script>

<aside class="word-panel" class:in-sheet={inSheet} class:embedded aria-label={m.vocabThisWordLabel()}>
	{#if !inSheet && !embedded}
		<div class="app-nav"><AppNav variant="rail" /></div>
	{/if}
	{#if word}
		<div class="body" style={`--tier-color: ${tierColor}`}>
			<section class="mastery">
				<span class="eyebrow">{m.vocabThisWordLabel()}</span>
				<div class="headline">
					<span class="score">{masteryScore.toFixed(2)}</span>
					<span class="caption">{m.vocabMasteryLabel()} · {statusLabel(word.status)}</span>
				</div>
				{#if word.isAssessmentEstimate}
					<span class="assessment-estimate" title={m.vocabAssessmentEstimateHint()}>
						{m.vocabAssessmentEstimateLabel()}
					</span>
				{:else if word.isImportEstimate}
					<span class="assessment-estimate">
						{m.vocabAnkiEstimateLabel()}
					</span>
				{/if}
				<div class="mastery-bar">
					<span style={`flex: ${Math.round(masteryScore * 100)} 1 0`}></span>
					<span style={`flex: ${100 - Math.round(masteryScore * 100)} 1 0`} class="rest"></span>
				</div>

				{#if points.length >= 2}
					<div class="chart">
						<svg viewBox={`0 0 ${CHART_W} ${CHART_H}`} preserveAspectRatio="none" aria-hidden="true">
							<polyline points={areaPoints} class="area" />
							<polyline points={polyline} class="line" />
							{#if nextTier}
								<line
									x1="0"
									y1={yFor(nextTier.min)}
									x2={CHART_W}
									y2={yFor(nextTier.min)}
									class="guide"
								/>
							{/if}
						</svg>
						{#if nextTier}
							<span class="guide-label">
								{m.vocabNextTierThreshold({
									tier: statusLabel(nextTier.name),
									score: nextTier.min.toFixed(2)
								})}
							</span>
						{/if}
						{#if lastPointTone}
							<span
								class="last-dot {lastPointTone}"
								style={`left:${((CHART_W - CHART_PAD) / CHART_W) * 100}%; top:${(yFor(points[points.length - 1]) / CHART_H) * 100}%`}
								aria-hidden="true"
							></span>
						{/if}
					</div>
				{/if}
			</section>

			<div class="counts">
				<span><span class="n">{reviewCount}</span><span class="k">{m.vocabReviewsLabel()}</span></span>
				<span><span class="n">{correctPercent}</span><span class="k">{m.vocabCorrectLabel()}</span></span>
				<span><span class="n">{contextCount}</span><span class="k">{m.vocabContextsLabel()}</span></span>
			</div>

			<section class="log">
				<span class="eyebrow">{m.vocabReviewLogLabel()}</span>
				{#if history.length === 0}
					<p class="quiet">{m.vocabNoReviews()}</p>
				{:else}
					<ul>
						{#each history as event, i (event.reviewedAt + i)}
							<li class:highlight={i === highlightIndex}>
								<span class="left">
									<span
										class="dot"
										class:partial={event.outcome > 0 && event.outcome < 1}
										class:miss={event.outcome <= 0}
										aria-hidden="true"
									></span>
									{dateFormatter.format(new Date(event.reviewedAt))} · {reviewTypeLabel(
										event.mode,
										event.skill,
										event.source
									)}
								</span>
								<span class="delta">{deltaFor(i)}</span>
							</li>
						{/each}
					</ul>
				{/if}
			</section>
		</div>

	{:else}
		<div class="body"></div>
	{/if}

	<div class="bottom">
		{#if !inSheet && !embedded}
			<StudySettings {hasAccount} />
		{/if}
	</div>
</aside>

<style>
	/* Mirrors StudyPanel's shell measurement for measurement -- same sticky
	   full-height column, same three regions -- so moving between the reading
	   view and vocabulary doesn't shift the right edge of the app. */
	.word-panel {
		position: sticky;
		top: 0;
		display: flex;
		height: 100vh;
		flex: 0 0 19.75rem;
		/* See StudyPanel: keep min-width:auto from letting content beat the
		   fixed basis and widen the rail. */
		min-width: 0;
		flex-direction: column;
		border-left: 1px solid color-mix(in srgb, var(--sub-color) 50%, transparent);
		background: var(--sub-alt-color);
		overflow: visible;
	}

	/* Primary navigation, pinned above the scrolling body. Matches the
	   .app-nav wrapper in StudyPanel / PracticePanel so every right rail
	   carries it the same way. */
	.app-nav {
		flex: 0 0 auto;
		padding: 1.25rem 1.125rem 0;
	}

	.body {
		display: flex;
		flex: 1 1 auto;
		min-height: 0;
		flex-direction: column;
		gap: 1.375rem;
		overflow-y: auto;
		padding: 1.375rem 1.125rem;
	}

	.eyebrow {
		font-family: var(--font-mono);
		font-size: var(--text-label-sm);
		letter-spacing: var(--tracking-label);
		text-transform: uppercase;
		color: var(--sub-color);
	}

	.mastery {
		display: flex;
		flex-direction: column;
		gap: 0.75rem;
	}

	.headline {
		display: flex;
		align-items: baseline;
		gap: 0.5rem;
	}

	.score {
		font-family: var(--font-display);
		font-size: var(--text-title-lg);
		line-height: 1;
		color: var(--text-color);
	}

	.caption {
		font-family: var(--font-body);
		font-size: var(--text-body-sm);
		color: color-mix(in srgb, var(--sub-color) 70%, var(--bg-color));
	}

	.assessment-estimate {
		align-self: flex-start;
		margin-top: -0.25rem;
		padding: 0.2rem 0.38rem;
		border: 1px solid color-mix(in srgb, var(--tier-color) 45%, transparent);
		border-radius: var(--radius-xs);
		color: color-mix(in srgb, var(--tier-color) 80%, var(--sub-color));
		font-family: var(--font-mono);
		font-size: var(--text-label-sm);
		letter-spacing: var(--tracking-label);
		text-transform: uppercase;
	}

	.mastery-bar {
		display: flex;
		height: 8px;
		overflow: hidden;
		border-radius: var(--radius-sm);
		background: var(--bg-color);
	}

	.mastery-bar span {
		background: var(--tier-color);
	}

	.mastery-bar .rest {
		background: transparent;
	}

	.chart {
		position: relative;
		height: 80px;
		overflow: hidden;
		border: 1px solid color-mix(in srgb, var(--sub-color) 18%, transparent);
		border-radius: var(--radius-sm);
		background: var(--bg-color);
	}

	.chart svg {
		position: absolute;
		inset: 0;
		width: 100%;
		height: 100%;
	}

	.chart .line {
		fill: none;
		stroke: var(--tier-color);
		stroke-width: 1.6;
		stroke-linejoin: round;
	}

	.chart .area {
		fill: color-mix(in srgb, var(--tier-color) 13%, transparent);
		stroke: none;
	}

	.chart .last-dot {
		position: absolute;
		width: 6px;
		height: 6px;
		border-radius: 50%;
		transform: translate(-50%, -50%);
		background: var(--success-color);
	}

	.chart .last-dot.miss {
		background: var(--error-color);
	}

	.chart .guide {
		stroke: color-mix(in srgb, var(--main-color) 28%, transparent);
		stroke-width: 1;
		stroke-dasharray: 3 4;
	}

	.guide-label {
		position: absolute;
		top: 4px;
		right: 8px;
		font-family: var(--font-mono);
		font-size: var(--text-label-sm);
		letter-spacing: var(--tracking-label);
		text-transform: uppercase;
		color: color-mix(in srgb, var(--sub-color) 70%, var(--bg-color));
	}

	.counts {
		display: flex;
		justify-content: space-between;
		padding: 0.75rem 0;
		border-top: 1px solid color-mix(in srgb, var(--sub-color) 25%, transparent);
		border-bottom: 1px solid color-mix(in srgb, var(--sub-color) 25%, transparent);
	}

	.counts > span {
		display: flex;
		flex-direction: column;
		gap: 0.25rem;
	}

	.counts .n {
		font-family: var(--font-display);
		font-size: var(--text-title-sm);
		color: var(--text-color);
	}

	.counts .k {
		font-family: var(--font-mono);
		font-size: var(--text-label-sm);
		letter-spacing: var(--tracking-label);
		text-transform: uppercase;
		color: color-mix(in srgb, var(--sub-color) 70%, var(--bg-color));
	}

	.log {
		display: flex;
		flex-direction: column;
		gap: 0.625rem;
	}

	.log ul {
		display: flex;
		margin: 0;
		flex-direction: column;
		gap: 0.4375rem;
		padding: 0;
		list-style: none;
	}

	.log li {
		display: flex;
		align-items: center;
		justify-content: space-between;
		gap: 0.5rem;
		font-family: var(--font-mono);
		font-size: var(--text-label-sm);
		color: color-mix(in srgb, var(--sub-color) 70%, var(--bg-color));
	}

	.log li.highlight {
		margin: 0 -6px;
		padding: 3px 6px;
		border-radius: var(--radius-xs);
		background: color-mix(in srgb, var(--bg-color) 70%, transparent);
	}

	.log .left {
		display: flex;
		align-items: center;
		gap: 0.4375rem;
	}

	.log .dot {
		width: 8px;
		height: 8px;
		flex: 0 0 auto;
		border-radius: var(--radius-xs);
		background: var(--success-color);
	}

	.log .dot.miss {
		background: var(--error-color);
	}

	.log .dot.partial {
		background: var(--main-color);
	}

	.log .delta {
		color: var(--text-color);
	}

	.quiet {
		margin: 0;
		font-family: var(--font-display);
		font-style: italic;
		font-size: var(--text-body-sm);
		color: var(--sub-color);
	}

	.bottom {
		position: relative;
		z-index: 1;
		flex: 0 0 auto;
	}

	/* Mobile: the word panel is delivered as the BottomSheet body (see
	   vocab/+layout). The desktop `right` instance hides -- mirrors StudyPanel
	   -- and the sheet copy sheds its sticky full-height shell so the sheet
	   owns scrolling. Above 700px it stays the desktop column at every width. */
	/* Embedded (Word Storm recap): the host owns the shell and the padding. */
	.word-panel.embedded {
		position: static;
		height: auto;
		flex: 1 1 auto;
		border: 0;
		background: transparent;
	}

	.word-panel.embedded .body {
		flex: 0 0 auto;
		overflow-y: visible;
		padding: 0;
	}

	@media (max-width: 700px) {
		.word-panel:not(.in-sheet):not(.embedded) {
			display: none;
		}

		.word-panel.in-sheet {
			position: static;
			height: auto;
			flex: 1 1 auto;
			border: 0;
			background: transparent;
		}

		.word-panel.in-sheet .body {
			flex: 0 0 auto;
			overflow-y: visible;
		}
	}
</style>
