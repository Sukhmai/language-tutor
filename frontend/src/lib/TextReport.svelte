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
		DEFAULT_PRESET,
		MASTERY_TIERS,
		POOL_PRESETS,
		buildCoverage,
		buildLexemeIndex,
		isPipelineComplete,
		mergeSavedSenses,
		poolCardLoad,
		poolCoverageGain,
		readTimeMinutes,
		selectPreset,
		tokenAnchorId,
		unknownLexemes,
		type PoolPresetId,
		type StudyChip
	} from '$lib/textReport';

	// inSheet: rendered inside the mobile bottom sheet -- tap targets grow and
	// the sheet body owns scrolling. expanded: the sheet is at its full detent,
	// so the coverage breakdown and the completed checklist open.
	let { inSheet = false, expanded = false }: { inSheet?: boolean; expanded?: boolean } = $props();

	// How much of the unknown list is shown before the +N control. The pool is
	// the primary surface now; the list below it is a source to reach into.
	const UNKNOWN_PREVIEW = 8;
	// Pointer travel before a grip press becomes a drag rather than a tap.
	const DRAG_THRESHOLD_PX = 6;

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

	// ---- pool -------------------------------------------------------------
	// Membership itself lives on the studyReport singleton: the commit button
	// (panel footer) and HoverToken (the passage) both need to read it, and
	// neither is reachable from here by props.
	let preset = $state<PoolPresetId>(DEFAULT_PRESET);
	// Set once the reader adds or removes anything by hand, which is what turns
	// a preset tap into a destructive action worth confirming.
	let poolEdited = $state(false);
	let pendingPreset = $state<PoolPresetId | null>(null);

	const chipsByKey = $derived(new Map(unknownChips.map((chip) => [chip.key, chip])));
	const poolChips = $derived(
		studyReport.poolKeys
			.map((key) => chipsByKey.get(key))
			.filter((chip): chip is StudyChip => chip !== undefined)
	);
	const pooledKeys = $derived(new Set(poolChips.map((chip) => chip.key)));
	const remainingChips = $derived(unknownChips.filter((chip) => !pooledKeys.has(chip.key)));
	const visibleRemaining = $derived(
		unknownExpanded ? remainingChips : remainingChips.slice(0, UNKNOWN_PREVIEW)
	);
	const hiddenRemainingCount = $derived(remainingChips.length - visibleRemaining.length);

	function presetSize(target: number): number {
		return Math.min(target, unknownChips.length);
	}

	function presetLabel(id: PoolPresetId, size: number): string {
		if (id === 'light') return m.studyPoolPresetLight({ count: size });
		if (id === 'deep') return m.studyPoolPresetDeep({ count: size });
		return m.studyPoolPresetSteady({ count: size });
	}

	const activePresetLabel = $derived(
		presetLabel(preset, presetSize(POOL_PRESETS.find((p) => p.id === preset)?.target ?? 0))
	);

	function applyPreset(id: PoolPresetId) {
		const target = POOL_PRESETS.find((p) => p.id === id)?.target ?? 0;
		preset = id;
		pendingPreset = null;
		poolEdited = false;
		studyReport.setPool(selectPreset(unknownChips, target));
	}

	function choosePreset(id: PoolPresetId) {
		// Never silently discard hand edits -- confirm inline in the rationale
		// line's place instead.
		if (poolEdited && studyReport.poolKeys.length > 0) {
			pendingPreset = id;
			return;
		}
		applyPreset(id);
	}

	function addToPool(chip: StudyChip) {
		poolEdited = true;
		pendingPreset = null;
		studyReport.addToPool(chip.key);
	}

	function removeFromPool(chip: StudyChip) {
		poolEdited = true;
		pendingPreset = null;
		studyReport.removeFromPool(chip.key);
	}

	// A word saved from the passage while it was staged is no longer unknown,
	// so it must fall out of the pool. Pruning here rather than bookkeeping in
	// the store keeps one definition of "what can be pooled": the unknown list.
	$effect(() => {
		const keys = studyReport.poolKeys;
		const kept = keys.filter((key) => chipsByKey.has(key));
		if (kept.length !== keys.length) studyReport.setPool(kept);
	});

	// After a commit the panel footer asks for the next batch. Refilling here
	// rather than there keeps preset selection in the one place that has the
	// chip list.
	let lastRefill = $state(0);
	$effect(() => {
		const token = studyReport.refillToken;
		if (token === lastRefill) return;
		lastRefill = token;
		applyPreset(preset);
	});

	// ---- drag -------------------------------------------------------------
	type DragZone = 'pool' | 'unknown';
	type DragState = {
		key: string;
		from: DragZone;
		pointerId: number;
		startX: number;
		startY: number;
		x: number;
		y: number;
		started: boolean;
	};

	let drag = $state<DragState | null>(null);
	let dropZone = $state<DragZone | null>(null);
	const dragging = $derived(drag?.started === true);
	const dragChip = $derived(drag ? chipsByKey.get(drag.key) : undefined);
	// The pool previews the result of the drop in its header: dropping into the
	// pool adds one, releasing a pool chip anywhere else removes one.
	const previewAdd = $derived(dragging && drag?.from === 'unknown' && dropZone === 'pool');
	const previewRemove = $derived(dragging && drag?.from === 'pool' && dropZone !== 'pool');

	function zoneAt(x: number, y: number): DragZone | null {
		const element = document.elementFromPoint(x, y);
		const zone = element?.closest('[data-drop-zone]')?.getAttribute('data-drop-zone');
		return zone === 'pool' || zone === 'unknown' ? zone : null;
	}

	function startDrag(event: PointerEvent, chip: StudyChip, from: DragZone) {
		// Left button / primary contact only; anything else stays a plain click
		// so the label's open-in-a-new-tab affordances are untouched.
		if (event.button !== 0) return;
		(event.currentTarget as HTMLElement).setPointerCapture(event.pointerId);
		drag = {
			key: chip.key,
			from,
			pointerId: event.pointerId,
			startX: event.clientX,
			startY: event.clientY,
			x: event.clientX,
			y: event.clientY,
			started: false
		};
	}

	function moveDrag(event: PointerEvent) {
		if (!drag || event.pointerId !== drag.pointerId) return;
		const dx = event.clientX - drag.startX;
		const dy = event.clientY - drag.startY;
		if (!drag.started && Math.hypot(dx, dy) < DRAG_THRESHOLD_PX) return;

		if (!drag.started) {
			drag.started = true;
			studyReport.setDragging(drag.key);
		}
		// The ghost is pointer-events:none, so this reads the zone under the
		// cursor and not the ghost itself.
		event.preventDefault();
		drag.x = event.clientX;
		drag.y = event.clientY;
		dropZone = zoneAt(event.clientX, event.clientY);
	}

	function endDrag(event: PointerEvent) {
		if (!drag || event.pointerId !== drag.pointerId) return;
		const state = drag;
		const target = dropZone;
		cancelDrag();
		if (!state.started) return;

		const chip = chipsByKey.get(state.key);
		if (!chip) return;
		if (state.from === 'unknown' && target === 'pool') addToPool(chip);
		// Releasing a pool chip anywhere that is not the pool removes it --
		// the unknown list is where it lands, but the whole rest of the panel
		// works as a target so the gesture is forgiving.
		else if (state.from === 'pool' && target !== 'pool') removeFromPool(chip);
	}

	function cancelDrag() {
		drag = null;
		dropZone = null;
		studyReport.setDragging(null);
	}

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

<svelte:window
	onkeydown={(event) => {
		if (event.key === 'Escape' && drag) cancelDrag();
	}}
/>

{#snippet chip(item: StudyChip, zone: DragZone)}
	{@const next = nextOccurrence(item)}
	<span class="chip" class:chip-pool={zone === 'pool'} class:chip-ghosted={drag?.key === item.key && dragging}>
		<!-- The grip is the only drag origin. A mousedown on the label must
		     never start a drag, or the reader loses "click a word to find it". -->
		<span
			class="grip"
			role="button"
			tabindex="-1"
			aria-label={m.studyChipGripLabel({ lemma: item.lemma })}
			onpointerdown={(event) => startDrag(event, item, zone)}
			onpointermove={moveDrag}
			onpointerup={endDrag}
			onpointercancel={cancelDrag}
		>⠿</span>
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
		{#if zone === 'pool'}
			<button
				type="button"
				class="chip-action"
				aria-label={m.studyChipRemoveLabel({ lemma: item.lemma })}
				onclick={() => removeFromPool(item)}
			>×</button>
		{:else}
			<button
				type="button"
				class="chip-action chip-add"
				aria-label={m.studyChipAddLabel({ lemma: item.lemma })}
				onclick={() => addToPool(item)}
			>+</button>
		{/if}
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

<div class="report" class:no-scroll={dragging} class:in-sheet={inSheet}>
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
			<section
				class="pool"
				class:pool-empty={poolChips.length === 0}
				class:pool-hover={previewAdd}
				data-drop-zone="pool"
			>
				{#if poolChips.length > 0}
					<div class="pool-head">
						<p class="pool-title">{m.studyPoolLabel({ count: poolChips.length })}</p>
						{#if previewAdd}
							<span class="pool-hint pool-hint-add">
								{m.studyPoolDropToAdd({ count: poolChips.length + 1 })}
							</span>
						{:else if previewRemove}
							<span class="pool-hint">
								{m.studyPoolReleaseToRemove({ count: poolChips.length - 1 })}
							</span>
						{/if}
					</div>
				{/if}

				<div class="presets" role="group">
					{#each POOL_PRESETS as option (option.id)}
						<button
							type="button"
							class="preset"
							class:active={preset === option.id && poolChips.length > 0}
							aria-pressed={preset === option.id && poolChips.length > 0}
							onclick={() => choosePreset(option.id)}
						>
							{presetLabel(option.id, presetSize(option.target))}
						</button>
					{/each}
				</div>

				{#if pendingPreset}
					<p class="rationale confirm">
						{m.studyPoolReplaceEdits()}
						<button type="button" class="confirm-action" onclick={() => applyPreset(pendingPreset!)}>
							{m.studyPoolReplaceYes()}
						</button>
						<span aria-hidden="true">/</span>
						<button type="button" class="confirm-action" onclick={() => (pendingPreset = null)}>
							{m.studyPoolReplaceNo()}
						</button>
					</p>
				{:else if poolChips.length === 0}
					<p class="rationale empty-hint">{m.studyPoolEmptyHint()}</p>
				{:else if poolEdited}
					<p class="rationale">
						{m.studyPoolRationaleEdited({
							preset: activePresetLabel,
							coverage: Math.round(poolCoverageGain(poolChips.length, coverage.total) * 100),
							cards: poolCardLoad(poolChips.length)
						})}
					</p>
				{:else}
					<p class="rationale">{m.studyPoolRationale({ count: poolChips.length })}</p>
				{/if}

				{#if poolChips.length > 0 || previewAdd}
					<div class="chips">
						{#each poolChips as item (item.key)}
							<span class="chip-slot" animate:flip={{ duration: 200 }}>
								{@render chip(item, 'pool')}
							</span>
						{/each}
						{#if previewAdd}
							<span class="drop-slot" aria-hidden="true"></span>
						{/if}
					</div>
				{/if}
			</section>

			<section class="unknown" data-drop-zone="unknown">
				<div class="unknown-head">
					<p class="eyebrow">{m.studyUnknownRemaining({ count: remainingChips.length })}</p>
					<span class="drag-hint">{m.studyChipDragHint()}</span>
				</div>
				<div class="chips">
					{#if previewRemove}
						<span class="drop-slot drop-slot-remove" aria-hidden="true"></span>
					{/if}
					{#each visibleRemaining as item (item.key)}
						<span class="chip-slot" animate:flip={{ duration: 200 }}>
							{@render chip(item, 'unknown')}
						</span>
					{/each}
					{#if hiddenRemainingCount > 0}
						<button type="button" class="chip chip-more" onclick={() => (unknownExpanded = true)}>
							{m.studyChipsMore({ count: hiddenRemainingCount })}
						</button>
					{:else if unknownExpanded && remainingChips.length > UNKNOWN_PREVIEW}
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

{#if dragging && dragChip}
	<!-- A fixed follower rather than the live node: dragging the real chip out
	     of the flow would collapse the row it is being measured against. -->
	<span
		class="ghost"
		class:ghost-pool={drag?.from === 'pool'}
		style="left: {drag?.x ?? 0}px; top: {drag?.y ?? 0}px"
		aria-hidden="true"
	>
		<span class="grip">⠿</span>
		<span class="chip-link">
			<span>{dragChip.lemma}</span>
			<span class="chip-count">{m.studyChipSeenCount({ count: dragChip.count })}</span>
		</span>
	</span>
{/if}

<style>
	.report {
		display: flex;
		min-height: 0;
		min-width: 0;
		flex: 1 1 auto;
		flex-direction: column;
		/* Tighter than the old 1.5rem: the pool card brings its own padding. */
		gap: 1rem;
		overflow-y: auto;
		padding: 0rem 1.125rem 1.375rem;
	}

	/* A drag inside a scrolling panel otherwise scrolls the panel out from
	   under the pointer, especially on touch. */
	.report.no-scroll {
		overflow-y: hidden;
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
		font-size: 0.625rem;
		letter-spacing: 0.12em;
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
		font-size: 1.0625rem;
	}

	.count-label {
		color: var(--sub-color);
		font-family: var(--font-mono);
		font-size: 0.5625rem;
		letter-spacing: 0.06em;
		text-transform: uppercase;
	}

	/* --- pool ------------------------------------------------------------ */

	.pool {
		display: flex;
		flex-direction: column;
		gap: 0.6875rem;
		padding: 0.8125rem;
		border: 1px solid var(--tier-learning);
		border-radius: 5px;
		background: color-mix(in srgb, var(--tier-learning) 10%, transparent);
		transition: box-shadow 120ms ease;
	}

	/* Nothing staged yet: an outline of a container rather than a filled one. */
	.pool.pool-empty {
		border: 1px dashed color-mix(in srgb, var(--sub-color) 70%, transparent);
		background: none;
	}

	.pool.pool-hover {
		box-shadow: 0 0 0 3px color-mix(in srgb, var(--tier-learning) 14%, transparent);
	}

	.pool-head {
		display: flex;
		align-items: baseline;
		justify-content: space-between;
		gap: 0.5rem;
		/* Wrap rather than nowrap: longer locales (es) overflow the fixed-width
		   rail on one line. Stacking keeps the title and hint both readable. */
		flex-wrap: wrap;
	}

	.pool-title {
		margin: 0;
		color: var(--tier-learning);
		font-family: var(--font-mono);
		font-size: 0.625rem;
		letter-spacing: 0.12em;
		text-transform: uppercase;
	}

	.pool-hint {
		color: var(--sub-color);
		font-family: var(--font-mono);
		font-size: 0.5625rem;
		letter-spacing: 0.06em;
		text-transform: uppercase;
	}

	.pool-hint-add {
		color: var(--tier-learning);
	}

	.presets {
		display: flex;
		border: 1px solid color-mix(in srgb, var(--sub-color) 50%, transparent);
		border-radius: 4px;
		overflow: hidden;
	}

	.preset {
		flex: 1 1 0;
		padding: 0.375rem 0.25rem;
		border: none;
		background: none;
		color: var(--sub-color);
		font-family: var(--font-mono);
		font-size: 0.625rem;
		letter-spacing: 0.06em;
		text-transform: uppercase;
		cursor: pointer;
	}

	/* Dividers on the middle button only, so the group reads as one control. */
	.preset:nth-child(2) {
		border-left: 1px solid color-mix(in srgb, var(--sub-color) 50%, transparent);
		border-right: 1px solid color-mix(in srgb, var(--sub-color) 50%, transparent);
	}

	.preset:hover:not(.active) {
		color: var(--main-color);
	}

	.preset.active {
		background: var(--main-color);
		color: var(--bg-color);
	}

	.rationale {
		margin: 0;
		color: var(--sub-color);
		font-family: var(--font-body);
		font-size: 0.75rem;
		line-height: 1.4;
	}

	.rationale.empty-hint {
		text-align: center;
		font-size: 0.8125rem;
	}

	.confirm {
		display: flex;
		align-items: baseline;
		gap: 0.375rem;
	}

	.confirm-action {
		padding: 0;
		border: none;
		background: none;
		color: var(--main-color);
		font-family: var(--font-mono);
		font-size: 0.625rem;
		letter-spacing: 0.04em;
		text-transform: uppercase;
		text-decoration: underline;
		cursor: pointer;
	}

	/* --- unknown list ---------------------------------------------------- */

	.unknown {
		display: flex;
		flex-direction: column;
		gap: 0.5625rem;
	}

	.unknown-head {
		display: flex;
		align-items: baseline;
		justify-content: space-between;
		gap: 0.5rem;
		/* Wrap rather than nowrap: longer locales (es) overflow the fixed-width
		   rail on one line. Stacking keeps the label and hint both readable. */
		flex-wrap: wrap;
	}

	.drag-hint {
		color: var(--sub-color);
		font-family: var(--font-mono);
		font-size: 0.5625rem;
		letter-spacing: 0.04em;
		text-transform: uppercase;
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
		border-radius: 999px;
		background: none;
		color: var(--text-color);
		font-family: var(--font-body);
		font-size: 0.8125rem;
		overflow: hidden;
	}

	.chip-pool {
		border-color: var(--tier-learning);
		background: color-mix(in srgb, var(--tier-learning) 16%, transparent);
	}

	/* The dragged chip's own slot: a hole, so the row keeps its shape. */
	.chip-ghosted {
		border-style: dashed;
		border-color: color-mix(in srgb, var(--sub-color) 55%, transparent);
		background: color-mix(in srgb, var(--sub-color) 8%, transparent);
		opacity: 0.55;
	}

	.grip {
		display: flex;
		align-items: center;
		padding: 0 4px 0 6px;
		color: var(--sub-color);
		font-family: var(--font-mono);
		font-size: 0.6875rem;
		cursor: grab;
		/* Without this a touch drag is claimed by the panel's own scroller. */
		touch-action: none;
		user-select: none;
	}

	.chip-pool .grip {
		color: var(--tier-learning);
	}

	.chip-link {
		display: inline-flex;
		align-items: baseline;
		gap: 0.3rem;
		padding: 3px 6px 3px 2px;
		color: var(--text-color);
		text-decoration: none;
		transition: color 150ms ease;
	}

	a.chip-link:hover,
	a.chip-link:focus-visible {
		color: var(--main-color);
	}

	a.chip-link:focus-visible {
		outline: 1px solid var(--main-color);
		outline-offset: 2px;
	}

	.chip-count {
		color: var(--sub-color);
		font-family: var(--font-mono);
		font-size: 0.625rem;
	}

	a.chip-link:hover .chip-count,
	a.chip-link:focus-visible .chip-count {
		color: currentColor;
	}

	/* Not decoration: this is the accessible, touch and keyboard path. Drag is
	   only ever an accelerator, so these must never be removed. */
	.chip-action {
		padding: 0 6px;
		border: none;
		border-left: 1px solid color-mix(in srgb, var(--sub-color) 50%, transparent);
		background: none;
		color: var(--tier-learning);
		font-family: var(--font-mono);
		font-size: 0.6875rem;
		cursor: pointer;
	}

	.chip-pool .chip-action {
		border-left-color: color-mix(in srgb, var(--tier-learning) 40%, transparent);
	}

	.chip-add {
		color: var(--main-color);
		font-size: 0.75rem;
	}

	.chip-action:hover {
		background: color-mix(in srgb, var(--main-color) 12%, transparent);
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

	.drop-slot {
		display: inline-flex;
		height: 24px;
		padding: 0 22px;
		border: 1px dashed var(--tier-learning);
		border-radius: 999px;
		background: color-mix(in srgb, var(--tier-learning) 6%, transparent);
	}

	.drop-slot-remove {
		border-color: color-mix(in srgb, var(--sub-color) 55%, transparent);
		background: color-mix(in srgb, var(--sub-color) 8%, transparent);
		padding: 0 24px;
	}

	.ghost {
		position: fixed;
		z-index: 20;
		display: inline-flex;
		align-items: stretch;
		border: 1px solid color-mix(in srgb, var(--sub-color) 70%, transparent);
		border-radius: 999px;
		background: var(--bg-color);
		box-shadow: 0 8px 18px color-mix(in srgb, var(--text-color) 30%, transparent);
		color: var(--text-color);
		font-family: var(--font-body);
		font-size: 0.8125rem;
		transform: translate(-1.25rem, -0.75rem) rotate(-3deg);
		pointer-events: none;
	}

	.ghost.ghost-pool {
		border-color: var(--tier-learning);
	}

	.ghost.ghost-pool .grip {
		color: var(--tier-learning);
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

	.report.in-sheet .preset {
		min-height: 38px;
		font-size: 10px;
	}

	.report.in-sheet .chip {
		height: 36px;
		align-items: stretch;
		font-size: 15px;
	}

	.report.in-sheet .grip {
		min-width: 26px;
		justify-content: center;
		padding: 0;
		font-size: 14px;
	}

	.report.in-sheet .chip-action {
		min-width: 30px;
		display: grid;
		place-items: center;
		font-size: 15px;
	}

	.report.in-sheet .chip-link {
		padding: 0 6px 0 2px;
		align-items: center;
	}

	.report.in-sheet .chip-more {
		min-height: 36px;
		padding: 0 14px;
		font-size: 15px;
	}

	.report.in-sheet .coverage-head,
	.report.in-sheet .processing-head {
		min-height: 34px;
	}
</style>
