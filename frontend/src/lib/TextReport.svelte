<script lang="ts">
	import { goto } from '$app/navigation';
	import { page } from '$app/state';
	import { untrack } from 'svelte';
	import { flip } from 'svelte/animate';
	import { m } from '$lib/paraglide/messages.js';
	import { ProcessingStepStatus } from '$lib/gen/text/v1/text_pb';
	import { studyReport } from '$lib/studyReport.svelte';
	import { excerptPanel } from '$lib/excerptState.svelte';
	import TextProcessingChecklist from '$lib/TextProcessingChecklist.svelte';
	import { statusColorVar, statusLabel } from '$lib/wordLabels';
	import {
		MASTERY_TIERS,
		buildCoverage,
		buildLexemeIndex,
		isPipelineComplete,
		mergeSavedSenses,
		readTimeMinutes,
		tokenAnchorId,
		unknownLexemes,
		type StudyChip
	} from '$lib/textReport';
	import Eyebrow from '$lib/ui/Eyebrow.svelte';

	// inSheet: rendered inside the mobile bottom sheet -- tap targets grow and
	// the sheet body owns scrolling. expanded: the sheet is at its full detent,
	// so the coverage breakdown and the completed checklist open.
	let { inSheet = false, expanded = false }: { inSheet?: boolean; expanded?: boolean } = $props();

	// How much of the unknown list is shown before the +N control.
	const UNKNOWN_PREVIEW = 8;

	const slots = $derived(studyReport.slots);

	// Split deliberately: buildLexemeIndex never reads savedSenses, so saving a
	// word re-runs only the cheap coverage pass instead of re-walking every
	// token in the thread.
	const index = $derived(buildLexemeIndex(slots));
	const merged = $derived(mergeSavedSenses(slots));
	const coverage = $derived(buildCoverage(index, merged));
	const unknownChips = $derived(unknownLexemes(index, merged));

	const knownPercent = $derived(Math.round(coverage.knownShare * 100));
	const hasData = $derived(coverage.total > 0);

	const withSteps = $derived(slots.filter((slot) => slot.steps.length > 0));
	const incomplete = $derived(withSteps.filter((slot) => !isPipelineComplete(slot.steps)));
	const processing = $derived(incomplete.length > 0);
	// Newest, not oldest: when multiple passages are mounted, the newest one is
	// the one currently being processed. On the reading route there is only one.
	const checklistSlot = $derived(processing ? incomplete.at(-1) : withSteps.at(-1));

	// Skipped stages are intentionally absent from the checklist, so they must
	// also be absent from its summary denominator.
	const visibleSteps = $derived(
		checklistSlot?.steps.filter((step) => step.status !== ProcessingStepStatus.SKIPPED) ?? []
	);
	const stepsDone = $derived(
		visibleSteps.filter((step) => step.status === ProcessingStepStatus.COMPLETE).length
	);

	// The active pipeline is always visible; once it finishes, collapse back
	// to the summary but leave the completed steps available on demand.
	let completedChecklistOpen = $state(false);
	$effect(() => {
		if (processing) completedChecklistOpen = false;
	});
	const checklistOpen = $derived(processing || completedChecklistOpen);

	// Use the desktop rail's available height to show the complete text summary
	// immediately. The mobile sheet keeps the compact summary as its resting
	// state and opens the detail only when the user expands it to full height.
	let coverageOpen = $state(untrack(() => !inSheet));

	// The full sheet detent opens the coverage detail so the taller layout is
	// useful immediately. Keep the completed processing checklist collapsed,
	// matching its desktop resting state; it remains available on demand.
	$effect(() => {
		if (expanded) {
			coverageOpen = true;
		}
	});

	// On a video thread the excerpts card sits above this report, so the
	// coverage legend starts collapsed to make room. Once per thread; the
	// learner's own toggle wins after that.
	let collapsedForThread = '';
	$effect(() => {
		const threadId = excerptPanel.visible ? excerptPanel.threadId : '';
		if (threadId === '' || threadId === collapsedForThread) return;
		collapsedForThread = threadId;
		if (!expanded) coverageOpen = false;
	});

	let occurrenceIndexes = $state<Record<string, number>>({});
	let unknownExpanded = $state(false);

	const visibleUnknown = $derived(
		unknownExpanded ? unknownChips : unknownChips.slice(0, UNKNOWN_PREVIEW)
	);
	const hiddenUnknownCount = $derived(unknownChips.length - visibleUnknown.length);

	function nextOccurrence(chip: StudyChip) {
		const currentIndex = occurrenceIndexes[chip.key] ?? -1;
		return chip.locations[(currentIndex + 1) % chip.locations.length];
	}

	function advanceOccurrence(event: MouseEvent, chip: StudyChip) {
		// Keep normal links available for opening a chip in another tab/window.
		if (
			event.button !== 0 ||
			event.metaKey ||
			event.ctrlKey ||
			event.shiftKey ||
			event.altKey
		) {
			return;
		}

		const next = nextOccurrence(chip);
		const currentIndex = occurrenceIndexes[chip.key] ?? -1;
		event.preventDefault();
		occurrenceIndexes[chip.key] = (currentIndex + 1) % chip.locations.length;
		void goto(`${page.url.pathname}${page.url.search}#${tokenAnchorId(next.textId, next.tokenPosition)}`, {
			replaceState: true,
			noScroll: true
		});
	}
</script>

{#snippet chip(item: StudyChip)}
	{@const next = nextOccurrence(item)}
	<span class="chip">
		<a
			class="chip-link"
			href={`#${tokenAnchorId(next.textId, next.tokenPosition)}`}
			aria-label={m.studyChipOpenLabel({ lemma: item.lemma, count: item.count })}
			title={m.studyChipOpenLabel({ lemma: item.lemma, count: item.count })}
			onclick={(event) => advanceOccurrence(event, item)}
		>
			<span>{item.lemma}</span>
			<span class="chip-count" aria-hidden="true">{m.studyChipSeenCount({ count: item.count })}</span>
		</a>
	</span>
{/snippet}

{#snippet processingRow()}
	{#if checklistSlot}
		<section class="processing">
			<button
				type="button"
				class="processing-head"
				aria-expanded={checklistOpen}
				disabled={processing}
				onclick={() => {
					if (!processing) completedChecklistOpen = !completedChecklistOpen;
				}}
			>
				<span class="processing-count"
					>{m.studyProcessingSteps({
						done: stepsDone,
						total: visibleSteps.length
					})}</span
				>
				<span class="processing-state">
					{processing ? m.processingInProgress() : m.processingComplete()}
					<span class="chevron" class:open={checklistOpen} aria-hidden="true">⌄</span>
				</span>
			</button>
			{#if incomplete.length > 1}
				<Eyebrow>{m.studyProcessingMultiple({ count: incomplete.length })}</Eyebrow>
			{/if}
			{#if checklistOpen}
				<div class="processing-body">
					<TextProcessingChecklist steps={checklistSlot.steps} />
				</div>
			{/if}
		</section>
	{/if}
{/snippet}

<div class="report" class:in-sheet={inSheet}>
	{#if hasData}
		<section class="coverage">
			<button
				type="button"
				class="coverage-head"
				aria-expanded={coverageOpen}
				onclick={() => (coverageOpen = !coverageOpen)}
			>
				<span>{m.studyThisTextLabel()}</span>
				<span class="chevron" class:open={coverageOpen} aria-hidden="true">⌄</span>
			</button>
			<p class="headline">
				<span class="headline-value">{knownPercent}%</span>
				<span class="headline-caption">{m.studyKnownToYou()}</span>
			</p>
			<div class="bar">
				{#each MASTERY_TIERS as tier (tier)}
					{#if coverage.counts[tier] > 0}
						<span
							class="bar-segment"
							style="flex: {coverage.counts[tier]} 1 0; background: var({statusColorVar(tier)})"
						></span>
					{/if}
				{/each}
			</div>
			{#if coverageOpen}
				<ul class="legend">
					{#each MASTERY_TIERS as tier (tier)}
						<li class="legend-row">
							<span class="legend-name">
								<span class="swatch" style="background: var({statusColorVar(tier)})"></span>
								{statusLabel(tier)}
							</span>
							<span class="legend-count">{coverage.counts[tier]}</span>
						</li>
					{/each}
				</ul>
				<div class="counts">
					<span class="count">
						<span class="count-value">{index.occurrences}</span>
						<span class="count-label">{m.studyWordsLabel()}</span>
					</span>
					<span class="count">
						<span class="count-value">{coverage.total}</span>
						<span class="count-label">{m.studyUniqueLabel()}</span>
					</span>
					<span class="count">
						<span class="count-value">{m.studyReadTimeValue({ minutes: readTimeMinutes(index.occurrences) })}</span>
						<span class="count-label">{m.studyReadTimeLabel()}</span>
					</span>
				</div>
			{/if}
		</section>

		{#if unknownChips.length > 0}
			<section class="unknown">
				<Eyebrow>{m.studyUnknownRemaining({ count: unknownChips.length })}</Eyebrow>
				<div class="chips">
					{#each visibleUnknown as item (item.key)}
						<span class="chip-slot" animate:flip={{ duration: 200 }}>
							{@render chip(item)}
						</span>
					{/each}
					{#if hiddenUnknownCount > 0}
						<button type="button" class="chip chip-more" onclick={() => (unknownExpanded = true)}>
							{m.studyChipsMore({ count: hiddenUnknownCount })}
						</button>
					{:else if unknownExpanded && unknownChips.length > UNKNOWN_PREVIEW}
						<button type="button" class="chip chip-more" onclick={() => (unknownExpanded = false)}>
							{m.studyChipsFewer()}
						</button>
					{/if}
				</div>
			</section>
		{/if}
	{:else if !processing}
		<p class="empty">{m.studyReportEmpty()}</p>
	{/if}

	<div class="processing-foot">
		{@render processingRow()}
	</div>
</div>

<style>
	.report {
		display: flex;
		min-height: 0;
		min-width: 0;
		flex: 1 1 auto;
		flex-direction: column;
		gap: 1rem;
		overflow-y: auto;
		padding: 0rem 1.125rem 1.375rem;
	}

	.coverage {
		display: flex;
		flex-direction: column;
		gap: 0.5rem;
	}

	.coverage-head {
		display: flex;
		width: 100%;
		align-items: center;
		justify-content: space-between;
		gap: 0.5rem;
		padding: 0;
		border: none;
		background: none;
		color: var(--sub-color);
		font-family: var(--font-mono);
		font-size: var(--text-label-sm);
		letter-spacing: var(--tracking-label);
		text-transform: uppercase;
		cursor: pointer;
	}

	.coverage-head:hover,
	.coverage-head:focus-visible {
		color: var(--main-color);
	}

	.headline {
		display: flex;
		align-items: baseline;
		gap: 0.5rem;
		margin: 0;
	}

	.headline-value {
		color: var(--text-color);
		font-family: var(--font-display);
		font-size: var(--text-title-lg);
		line-height: 1;
	}

	.headline-caption {
		color: var(--sub-color);
		font-family: var(--font-body);
		font-size: var(--text-body-sm);
	}

	.bar {
		display: flex;
		height: 0.5rem;
		border-radius: var(--radius-sm);
		background: var(--bg-color);
		overflow: hidden;
	}

	.legend {
		display: flex;
		flex-direction: column;
		gap: 0.375rem;
		margin: 0;
		padding: 0;
		list-style: none;
		font-family: var(--font-mono);
		font-size: var(--text-label-sm);
	}

	.legend-row {
		display: flex;
		align-items: center;
		justify-content: space-between;
		color: var(--sub-color);
	}

	.legend-name {
		display: flex;
		align-items: center;
		gap: 0.4375rem;
	}

	.swatch {
		width: 8px;
		height: 8px;
		flex-shrink: 0;
		border-radius: var(--radius-xs);
	}

	.legend-count {
		color: var(--text-color);
	}

	.counts {
		display: flex;
		justify-content: space-between;
		gap: 0.5rem;
		padding: 0.75rem 0 0;
		border-top: 1px solid color-mix(in srgb, var(--sub-color) 25%, transparent);
	}

	.count {
		display: flex;
		flex-direction: column;
		gap: 0.25rem;
	}

	.count-value {
		color: var(--text-color);
		font-family: var(--font-display);
		font-size: var(--text-title-sm);
	}

	.count-label {
		color: var(--sub-color);
		font-family: var(--font-mono);
		font-size: var(--text-label-sm);
		letter-spacing: var(--tracking-label);
		text-transform: uppercase;
	}

	/* --- unknown list ---------------------------------------------------- */

	.unknown {
		display: flex;
		flex-direction: column;
		gap: 0.5625rem;
	}

	/* --- chips ------------------------------------------------------------ */

	.chips {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		gap: 0.375rem;
	}

	.chip-slot {
		display: inline-flex;
	}

	.chip {
		display: inline-flex;
		align-items: stretch;
		border: 1px solid color-mix(in srgb, var(--sub-color) 50%, transparent);
		border-radius: var(--radius-pill);
		background: none;
		color: var(--text-color);
		font-family: var(--font-body);
		font-size: var(--text-body-sm);
		overflow: hidden;
	}

	.chip-link {
		display: inline-flex;
		align-items: baseline;
		gap: 0.3rem;
		padding: 3px 8px;
		color: var(--text-color);
		text-decoration: none;
		transition: color 150ms ease;
	}

	a.chip-link:hover,
	a.chip-link:focus-visible {
		color: var(--main-color);
	}

	a.chip-link:focus-visible {
		outline: var(--focus-ring);
		outline-offset: var(--focus-offset);
	}

	.chip-count {
		color: var(--sub-color);
		font-family: var(--font-mono);
		font-size: var(--text-label-sm);
	}

	a.chip-link:hover .chip-count,
	a.chip-link:focus-visible .chip-count {
		color: currentColor;
	}

	.chip-more {
		padding: 0.1875rem 0.625rem;
		border-color: color-mix(in srgb, var(--sub-color) 30%, transparent);
		color: var(--sub-color);
		cursor: pointer;
		transition: color 150ms ease;
	}

	.chip-more:hover {
		color: var(--main-color);
	}

	.empty {
		margin: 0;
		color: var(--sub-color);
		font-family: var(--font-body);
		font-size: var(--text-body-sm);
	}

	/* Pushes the completed-pipeline summary to the foot of the report. */
	.processing-foot {
		margin-top: auto;
	}

	.processing {
		display: flex;
		flex-direction: column;
		gap: 0.625rem;
		padding-top: 0.875rem;
		border-top: 1px solid color-mix(in srgb, var(--sub-color) 25%, transparent);
	}

	.processing-head {
		display: flex;
		width: 100%;
		align-items: center;
		justify-content: space-between;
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

	.processing-head:disabled {
		cursor: default;
	}

	.processing-state {
		display: flex;
		align-items: center;
		gap: 0.3rem;
		color: var(--sub-color);
	}

	.chevron {
		display: inline-block;
		transition: transform 150ms ease;
	}

	.chevron.open {
		transform: rotate(180deg);
	}

	/* The non-sheet report lives only in the desktop StudyPanel, which is
	   itself display:none below 700px (the mobile sheet renders the .in-sheet
	   copy instead), so it needs no breakpoint of its own. */

	/* --- touch sizing inside the bottom sheet --------------------------- */
	/* The sheet's own .body is the scroll container; let the report flow. */
	.report.in-sheet {
		padding: 0 12px;
		gap: 11px;
		flex: 0 0 auto;
		overflow-y: visible;
	}

	/* The sheet's peek row already carries the known-% headline and the thin
	   mastery bar. Don't repeat them in the body -- the "This text" disclosure
	   (tier legend + word count + read time) is the only part that adds
	   anything here. */
	.report.in-sheet .headline,
	.report.in-sheet .bar {
		display: none;
	}

	.report.in-sheet .chip {
		height: 36px;
		align-items: stretch;
		font-size: var(--text-body);
	}

	.report.in-sheet .chip-link {
		padding: 0 10px;
		align-items: center;
	}

	.report.in-sheet .chip-more {
		min-height: 36px;
		padding: 0 14px;
		font-size: var(--text-body);
	}

	.report.in-sheet .coverage-head,
	.report.in-sheet .processing-head {
		min-height: 34px;
	}
</style>
