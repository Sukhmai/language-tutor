<script lang="ts">
	// The reader's configuration of the shared BottomSheet: the study panel as a
	// mobile sheet. Owns the reader-specific detent nudges (pool pin, phrase
	// selection opens it, scroll retracts it) and wires the detent/height back
	// to the `readerUi` singleton so TextProgress / HoverToken can read them.
	// The drag/snap engine and sheet chrome live in BottomSheet.

	import { m } from '$lib/paraglide/messages.js';
	import { readerUi } from '$lib/readerUi.svelte';
	import { selection } from '$lib/selection.svelte';
	import { studyReport } from '$lib/studyReport.svelte';
	import {
		buildCoverage,
		buildLexemeIndex,
		mergeSavedSenses,
		MASTERY_TIERS
	} from '$lib/textReport';
	import { statusColorVar } from '$lib/wordLabels';
	import BottomSheet from '$lib/BottomSheet.svelte';
	import GlossInspector from '$lib/GlossInspector.svelte';
	import StudyPoolCommit from '$lib/StudyPoolCommit.svelte';
	import TextReport from '$lib/TextReport.svelte';

	const slots = $derived(studyReport.slots);
	const coverage = $derived(buildCoverage(buildLexemeIndex(slots), mergeSavedSenses(slots)));
	const knownPercent = $derived(Math.round(coverage.knownShare * 100));
	const hasData = $derived(coverage.total > 0);
	const poolCount = $derived(studyReport.poolKeys.length);

	const detent = $derived(readerUi.sheetDetent);
	const showInspector = $derived(readerUi.inspectedToken !== null || selection.range !== null);

	// --- pool-non-empty pins the sheet at >= peek ------------------------
	$effect(() => {
		if (poolCount > 0 && detent === 'retracted') readerUi.setDetent('peek');
	});

	// A resolved phrase selection opens the sheet so its actions are reachable.
	$effect(() => {
		if (selection.range && (detent === 'retracted' || detent === 'peek')) {
			readerUi.setDetent('half');
		}
	});

	// --- scroll-driven retract -----------------------------------------
	let lastScrollY = 0;
	let accumDown = 0;
	let idleTimer: ReturnType<typeof setTimeout> | undefined;

	function onScroll() {
		const y = window.scrollY;
		const dy = y - lastScrollY;
		lastScrollY = y;
		if (poolCount > 0) return; // pinned
		if (detent === 'half' || detent === 'full') return; // user opened it deliberately

		if (dy > 0) {
			accumDown += dy;
			if (accumDown > 24 && detent === 'peek') readerUi.setDetent('retracted');
		} else if (dy < 0) {
			accumDown = 0;
			if (detent === 'retracted') readerUi.setDetent('peek');
		}
		clearTimeout(idleTimer);
		idleTimer = setTimeout(() => {
			if (detent === 'retracted' && poolCount === 0) readerUi.setDetent('peek');
		}, 400);
	}

	$effect(() => {
		lastScrollY = window.scrollY;
		window.addEventListener('scroll', onScroll, { passive: true });
		return () => {
			window.removeEventListener('scroll', onScroll);
			clearTimeout(idleTimer);
		};
	});
</script>

<BottomSheet
	detent={readerUi.sheetDetent}
	onDetent={(d) => readerUi.setDetent(d)}
	onHeight={(px) => readerUi.setSheetHeight(px)}
	locked={studyReport.draggingKey !== null}
>
	{#snippet hairline()}
		{#each MASTERY_TIERS as tier (tier)}
			{#if coverage.counts[tier] > 0}
				<span style="flex: {coverage.counts[tier]} 1 0; background: var({statusColorVar(tier)})"></span>
			{/if}
		{/each}
	{/snippet}

	{#snippet peek()}
		<div class="peek-row">
			<div class="peek-summary">
				<div class="peek-headline">
					<span class="peek-pct">{hasData ? `${knownPercent}%` : '—'}</span>
					<span class="peek-caption">{m.studyKnownToYou()}</span>
				</div>
				<div class="peek-bar">
					{#each MASTERY_TIERS as tier (tier)}
						{#if coverage.counts[tier] > 0}
							<span
								style="flex: {coverage.counts[tier]} 1 0; background: var({statusColorVar(tier)})"
							></span>
						{/if}
					{/each}
				</div>
			</div>
			{#if poolCount > 0}
				<button type="button" class="peek-commit-open" onclick={() => readerUi.setDetent('half')}>
					{m.studyAddWords({ count: poolCount })}
				</button>
			{/if}
		</div>
	{/snippet}

	{#if showInspector}
		<GlossInspector />
	{/if}
	<div class="report-slot">
		<TextReport inSheet expanded={detent === 'full'} />
	</div>

	{#snippet footer()}
		<StudyPoolCommit inSheet />
	{/snippet}
</BottomSheet>

<style>
	.peek-row {
		display: flex;
		align-items: center;
		gap: 12px;
		padding: 4px 16px 12px;
	}

	.peek-summary {
		flex: 1 1 auto;
		min-width: 0;
		display: flex;
		flex-direction: column;
		gap: 6px;
	}

	.peek-headline {
		display: flex;
		align-items: baseline;
		gap: 6px;
	}

	.peek-pct {
		font-family: var(--font-display);
		font-size: 22px;
		line-height: 1;
		color: var(--text-color);
	}

	.peek-caption {
		font-family: var(--font-mono);
		font-size: 9px;
		letter-spacing: 0.1em;
		text-transform: uppercase;
		color: var(--sub-color);
	}

	.peek-bar {
		display: flex;
		height: 6px;
		border-radius: 4px;
		background: var(--bg-color);
		overflow: hidden;
	}

	.peek-commit-open {
		flex: 0 0 auto;
		height: 48px;
		padding: 0 16px;
		border: 1px solid var(--main-color);
		border-radius: 4px;
		background: var(--main-color);
		color: var(--bg-color);
		font-family: var(--font-mono);
		font-size: 10px;
		letter-spacing: 0.08em;
		text-transform: uppercase;
		cursor: pointer;
	}

	.report-slot {
		display: flex;
		flex-direction: column;
		flex: 1 1 auto;
		min-height: 0;
	}
</style>
