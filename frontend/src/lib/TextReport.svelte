<script lang="ts">
	import { m } from '$lib/paraglide/messages.js';
	import { ProcessingStepStatus } from '$lib/gen/text/v1/text_pb';
	import { studyReport } from '$lib/studyReport.svelte';
	import TextProcessingChecklist from '$lib/TextProcessingChecklist.svelte';
	import { statusColorVar, statusLabel } from '$lib/wordLabels';
	import {
		MASTERY_TIERS,
		buildCoverage,
		buildLexemeIndex,
		isPipelineComplete,
		mergeSavedSenses,
		newHereLexemes,
		readTimeMinutes,
		unknownLexemes
	} from '$lib/textReport';

	const CHIP_PREVIEW = 4;

	const slots = $derived(studyReport.slots);

	// Split deliberately: buildLexemeIndex never reads savedSenses, so saving a
	// word re-runs only the cheap coverage pass instead of re-walking every
	// token in the thread.
	const index = $derived(buildLexemeIndex(slots));
	const merged = $derived(mergeSavedSenses(slots));
	const coverage = $derived(buildCoverage(index, merged));
	const chips = $derived(newHereLexemes(index, merged));
	const unknownChips = $derived(unknownLexemes(index, merged));

	const knownPercent = $derived(Math.round(coverage.knownShare * 100));
	const hasData = $derived(coverage.total > 0);

	const withSteps = $derived(slots.filter((slot) => slot.steps.length > 0));
	const incomplete = $derived(withSteps.filter((slot) => !isPipelineComplete(slot.steps)));
	const processing = $derived(incomplete.length > 0);
	// Newest, not oldest: in a chat thread the reply you're waiting on is the
	// one you just triggered. On `/` there is only ever one, so the rule is
	// degenerate there.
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

	let chipsExpanded = $state(false);
	const visibleChips = $derived(chipsExpanded ? chips : chips.slice(0, CHIP_PREVIEW));
	const hiddenChipCount = $derived(Math.max(0, chips.length - CHIP_PREVIEW));
	let unknownChipsExpanded = $state(false);
	const visibleUnknownChips = $derived(
		unknownChipsExpanded ? unknownChips : unknownChips.slice(0, CHIP_PREVIEW)
	);
	const hiddenUnknownChipCount = $derived(Math.max(0, unknownChips.length - CHIP_PREVIEW));
</script>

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
				<p class="processing-note">{m.studyProcessingMultiple({ count: incomplete.length })}</p>
			{/if}
			{#if checklistOpen}
				<div class="processing-body">
					<TextProcessingChecklist steps={checklistSlot.steps} />
				</div>
			{/if}
		</section>
	{/if}
{/snippet}

<div class="report">
	{#if hasData}
		<section class="coverage">
			<p class="eyebrow">{m.studyThisTextLabel()}</p>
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
		</section>

		<section class="counts">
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
		</section>

		{#if chips.length > 0}
			<section class="new-here">
				<p class="eyebrow">{m.studyNewHereLabel()} · {chips.length}</p>
				<div class="chips">
					{#each visibleChips as lemma (lemma)}
						<span class="chip">{lemma}</span>
					{/each}
					{#if hiddenChipCount > 0 && !chipsExpanded}
						<button type="button" class="chip chip-more" onclick={() => (chipsExpanded = true)}>
							{m.studyChipsMore({ count: hiddenChipCount })}
						</button>
					{:else if chipsExpanded && hiddenChipCount > 0}
						<button type="button" class="chip chip-more" onclick={() => (chipsExpanded = false)}>
							{m.studyChipsFewer()}
						</button>
					{/if}
				</div>
			</section>
		{/if}

		{#if unknownChips.length > 0}
			<section class="new-here unknown-here">
				<p class="eyebrow">{m.studyUnknownLabel()} · {unknownChips.length}</p>
				<div class="chips">
					{#each visibleUnknownChips as lemma (lemma)}
						<span class="chip">{lemma}</span>
					{/each}
					{#if hiddenUnknownChipCount > 0 && !unknownChipsExpanded}
						<button type="button" class="chip chip-more" onclick={() => (unknownChipsExpanded = true)}>
							{m.studyChipsMore({ count: hiddenUnknownChipCount })}
						</button>
					{:else if unknownChipsExpanded && hiddenUnknownChipCount > 0}
						<button type="button" class="chip chip-more" onclick={() => (unknownChipsExpanded = false)}>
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
		flex: 1 1 auto;
		flex-direction: column;
		gap: 1.5rem;
		overflow-y: auto;
		padding: 1.375rem 1.125rem;
	}

	.eyebrow {
		margin: 0;
		color: var(--sub-color);
		font-family: var(--font-mono);
		font-size: 0.625rem;
		letter-spacing: 0.12em;
		text-transform: uppercase;
	}

	.coverage {
		display: flex;
		flex-direction: column;
		gap: 0.75rem;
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
		font-size: 1.875rem;
		line-height: 1;
	}

	.headline-caption {
		color: var(--sub-color);
		font-family: var(--font-body);
		font-size: 0.8125rem;
	}

	.bar {
		display: flex;
		height: 0.5rem;
		border-radius: 4px;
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
		font-size: 0.625rem;
		letter-spacing: 0.04em;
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
		border-radius: 2px;
	}

	.legend-count {
		color: var(--text-color);
	}

	.counts {
		display: flex;
		justify-content: space-between;
		gap: 0.5rem;
		padding: 0.75rem 0;
		border-top: 1px solid color-mix(in srgb, var(--sub-color) 25%, transparent);
		border-bottom: 1px solid color-mix(in srgb, var(--sub-color) 25%, transparent);
	}

	.count {
		display: flex;
		flex-direction: column;
		gap: 0.25rem;
	}

	.count-value {
		color: var(--text-color);
		font-family: var(--font-display);
		font-size: 1.0625rem;
	}

	.count-label {
		color: var(--sub-color);
		font-family: var(--font-mono);
		font-size: 0.5625rem;
		letter-spacing: 0.06em;
		text-transform: uppercase;
	}

	.new-here {
		display: flex;
		flex-direction: column;
		gap: 0.625rem;
	}

	.chips {
		display: flex;
		flex-wrap: wrap;
		gap: 0.375rem;
	}

	.chip {
		padding: 0.1875rem 0.625rem;
		border: 1px solid color-mix(in srgb, var(--sub-color) 55%, transparent);
		border-radius: 999px;
		background: none;
		color: var(--text-color);
		font-family: var(--font-body);
		font-size: 0.8125rem;
	}

	.chip-more {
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
		font-size: 0.8125rem;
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
		font-size: 0.625rem;
		letter-spacing: 0.06em;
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

	.processing-note {
		margin: 0;
		color: var(--sub-color);
		font-family: var(--font-mono);
		font-size: 0.5625rem;
		letter-spacing: 0.04em;
		text-transform: uppercase;
	}

	/* The panel collapses to a 68px icon rail here; none of this fits. */
	@media (max-width: 1100px) {
		.report {
			display: none;
		}
	}
</style>
