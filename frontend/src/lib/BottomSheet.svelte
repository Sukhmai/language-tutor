<script lang="ts">
	// The mobile study panel: a bottom sheet whose height is the immersion
	// control. Four detents -- retracted (a 3px coverage hairline), peek
	// (coverage % + bar + commit button), half (inspector + pool + unknown +
	// commit bar), full (adds the tier legend / counts / checklist / gesture
	// key). Detent state is owned by readerUi; this component is the drag/snap
	// engine and the detent-aware body.
	//
	// The desktop StudyPanel still renders (display:none at <=700px) so
	// [data-study-panel] stays in the DOM for the clamp fallbacks; this sheet
	// deliberately does NOT carry that attribute.

	import { tick } from 'svelte';
	import { m } from '$lib/paraglide/messages.js';
	import { readerUi, DETENT_ORDER, type SheetDetent } from '$lib/readerUi.svelte';
	import { selection } from '$lib/selection.svelte';
	import { studyReport } from '$lib/studyReport.svelte';
	import {
		buildCoverage,
		buildLexemeIndex,
		mergeSavedSenses,
		MASTERY_TIERS
	} from '$lib/textReport';
	import { statusColorVar } from '$lib/wordLabels';
	import ActionKey from '$lib/ActionKey.svelte';
	import GlossInspector from '$lib/GlossInspector.svelte';
	import StudyPoolCommit from '$lib/StudyPoolCommit.svelte';
	import TextReport from '$lib/TextReport.svelte';

	let {
		isReader = false,
		hasVideo = false
	}: { isReader?: boolean; hasVideo?: boolean } = $props();

	// --- coverage summary (for retracted hairline + peek headline) ----------
	const slots = $derived(studyReport.slots);
	const coverage = $derived(buildCoverage(buildLexemeIndex(slots), mergeSavedSenses(slots)));
	const knownPercent = $derived(Math.round(coverage.knownShare * 100));
	const hasData = $derived(coverage.total > 0);
	const poolCount = $derived(studyReport.poolKeys.length);
	const chipDragging = $derived(studyReport.draggingKey !== null);

	const detent = $derived(readerUi.sheetDetent);
	const bodyOpen = $derived(detent === 'half' || detent === 'full');

	// --- geometry ----------------------------------------------------------
	const SHEET_VH = 0.88;
	const HALF_VH = 0.41;
	const SNAP_DETENTS: SheetDetent[] = ['full', 'half', 'peek'];

	let viewportH = $state(0);
	let peekVisiblePx = $state(150); // measured: handle + peek block, incl. safe-area
	let sheetEl: HTMLElement | undefined = $state();
	let peekWrapEl: HTMLElement | undefined = $state();

	const sheetHeightPx = $derived(viewportH * SHEET_VH);

	function translateYFor(d: SheetDetent): number {
		// Before the first measure, keep the sheet fully off-screen so it
		// slides up into place rather than flashing at a wrong offset.
		if (!viewportH) return 10000;
		switch (d) {
			case 'full':
				return 0;
			case 'half':
				return sheetHeightPx - viewportH * HALF_VH;
			case 'peek':
				return sheetHeightPx - peekVisiblePx;
			case 'retracted':
			default:
				return sheetHeightPx; // fully below the viewport; hairline shows instead
		}
	}

	function visibleHeightFor(d: SheetDetent): number {
		switch (d) {
			case 'full':
				return sheetHeightPx;
			case 'half':
				return viewportH * HALF_VH;
			case 'peek':
				return peekVisiblePx;
			default:
				return 3;
		}
	}

	let translateY = $state(0);
	let dragActive = $state(false);

	// Keep the sheet parked on the settled detent whenever a drag isn't
	// driving it (scroll-retract, pool-pin, inspect() all move readerUi).
	$effect(() => {
		if (dragActive) return;
		translateY = translateYFor(detent);
		readerUi.setSheetHeight(visibleHeightFor(detent));
	});

	// --- measure viewport + peek height ----------------------------------
	function remeasure() {
		viewportH = window.innerHeight;
		if (peekWrapEl) peekVisiblePx = peekWrapEl.offsetHeight;
	}

	$effect(() => {
		remeasure();
		void tick().then(remeasure);
		window.addEventListener('resize', remeasure);
		window.addEventListener('orientationchange', remeasure);
		return () => {
			window.removeEventListener('resize', remeasure);
			window.removeEventListener('orientationchange', remeasure);
		};
	});

	// Re-measure once the peek block's content changes (commit button appears
	// when the pool fills, headline appears once analysis lands).
	$effect(() => {
		poolCount;
		hasData;
		void tick().then(remeasure);
	});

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

	// --- scroll-driven retract (reader only) ----------------------------
	let lastScrollY = 0;
	let accumDown = 0;
	let idleTimer: ReturnType<typeof setTimeout> | undefined;

	function onScroll() {
		if (!isReader) return;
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
		if (!isReader) return;
		lastScrollY = window.scrollY;
		window.addEventListener('scroll', onScroll, { passive: true });
		return () => {
			window.removeEventListener('scroll', onScroll);
			clearTimeout(idleTimer);
		};
	});

	// --- handle drag / snap --------------------------------------------
	let dragStartY = 0;
	let dragStartTranslate = 0;
	let dragStartDetent: SheetDetent = 'peek';
	let lastMoveY = 0;
	let lastMoveT = 0;
	let velocity = 0;

	function clampTranslate(ty: number): number {
		const min = translateYFor('full');
		const max = translateYFor('peek');
		if (ty < min) return min - (min - ty) * 0.55; // rubber-band past full
		if (ty > max) return max + (ty - max) * 0.55; // rubber-band past peek
		return ty;
	}

	function onHandleDown(event: PointerEvent) {
		if (chipDragging) return;
		(event.currentTarget as HTMLElement).setPointerCapture(event.pointerId);
		dragActive = true;
		dragStartY = event.clientY;
		dragStartTranslate = translateY;
		dragStartDetent = detent === 'retracted' ? 'peek' : detent;
		lastMoveY = event.clientY;
		lastMoveT = event.timeStamp;
		velocity = 0;
	}

	function onHandleMove(event: PointerEvent) {
		if (!dragActive) return;
		event.preventDefault();
		translateY = clampTranslate(dragStartTranslate + (event.clientY - dragStartY));
		const dt = event.timeStamp - lastMoveT;
		if (dt > 0) velocity = (event.clientY - lastMoveY) / dt; // px/ms, +down
		lastMoveY = event.clientY;
		lastMoveT = event.timeStamp;
	}

	function nearestDetent(ty: number): SheetDetent {
		let best: SheetDetent = 'peek';
		let bestDist = Infinity;
		for (const d of SNAP_DETENTS) {
			const dist = Math.abs(ty - translateYFor(d));
			if (dist < bestDist) {
				bestDist = dist;
				best = d;
			}
		}
		return best;
	}

	function onHandleUp() {
		if (!dragActive) return;
		dragActive = false;
		let target: SheetDetent;
		if (Math.abs(velocity) > 0.5) {
			// Flick: step one detent in the drag direction from where it started.
			const order = SNAP_DETENTS;
			const startIdx = order.indexOf(dragStartDetent);
			const dir = velocity < 0 ? -1 : 1; // up = toward 'full' (index 0)
			const nextIdx = Math.min(order.length - 1, Math.max(0, startIdx + dir));
			target = order[nextIdx];
		} else {
			target = nearestDetent(translateY);
		}
		readerUi.setDetent(target);
	}

	function stepDetent(dir: 1 | -1) {
		const idx = DETENT_ORDER.indexOf(detent);
		const next = Math.min(DETENT_ORDER.length - 1, Math.max(1, idx + dir)); // never below 'peek' via keys
		readerUi.setDetent(DETENT_ORDER[next]);
	}

	function onHandleKeydown(event: KeyboardEvent) {
		if (event.key === 'ArrowUp') {
			event.preventDefault();
			stepDetent(1);
		} else if (event.key === 'ArrowDown') {
			event.preventDefault();
			stepDetent(-1);
		}
	}

	function scrimTap() {
		readerUi.setDetent('peek');
	}

	const showInspector = $derived(
		isReader && (readerUi.inspectedToken !== null || selection.range !== null)
	);
</script>

{#if detent === 'retracted'}
	<!-- The bare page: only the coverage hairline, pinned to the bottom edge. -->
	<div class="hairline" aria-hidden="true">
		{#each MASTERY_TIERS as tier (tier)}
			{#if coverage.counts[tier] > 0}
				<span
					style="flex: {coverage.counts[tier]} 1 0; background: var({statusColorVar(tier)})"
				></span>
			{/if}
		{/each}
	</div>
{/if}

<div
	class="scrim"
	class:visible={bodyOpen}
	onclick={scrimTap}
	role="presentation"
></div>

<section
	bind:this={sheetEl}
	class="sheet"
	class:dragging={dragActive}
	class:hidden-retracted={detent === 'retracted'}
	data-bottom-sheet
	style="height: {SHEET_VH * 100}vh; transform: translateY({translateY}px)"
	aria-label={m.studyPanelLabel()}
>
	<div bind:this={peekWrapEl} class="peek-wrap">
		<button
			type="button"
			class="handle"
			aria-label={m.sheetHandleLabel()}
			aria-expanded={detent === 'full'}
			onpointerdown={onHandleDown}
			onpointermove={onHandleMove}
			onpointerup={onHandleUp}
			onpointercancel={onHandleUp}
			onkeydown={onHandleKeydown}
		>
			<span class="grip-bar"></span>
		</button>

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
								style="flex: {coverage.counts[tier]} 1 0; background: var({statusColorVar(
									tier
								)})"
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
	</div>

	<div class="body" class:locked={chipDragging}>
		{#if showInspector}
			<GlossInspector />
		{/if}
		<div class="report-slot">
			<TextReport inSheet expanded={detent === 'full'} />
		</div>
		{#if detent === 'full'}
			<div class="key-slot">
				<ActionKey variant="sheet" {hasVideo} />
			</div>
		{/if}
	</div>

	<div class="commit-slot" class:locked={chipDragging}>
		<StudyPoolCommit inSheet />
	</div>
</section>

<style>
	.hairline {
		position: fixed;
		left: 0;
		right: 0;
		bottom: env(safe-area-inset-bottom, 0);
		z-index: 20;
		display: flex;
		height: 3px;
		overflow: hidden;
	}

	.scrim {
		position: fixed;
		inset: 0;
		z-index: 19;
		background: color-mix(in srgb, var(--bg-color) 55%, transparent);
		opacity: 0;
		pointer-events: none;
		transition: opacity 200ms ease;
	}

	.scrim.visible {
		opacity: 1;
		pointer-events: auto;
	}

	.sheet {
		position: fixed;
		left: 0;
		right: 0;
		bottom: 0;
		z-index: 21;
		display: flex;
		flex-direction: column;
		background: var(--sub-alt-color);
		border-top: 1px solid var(--sub-color);
		border-radius: 16px 16px 0 0;
		box-shadow: 0 -14px 34px rgba(0, 0, 0, 0.16);
		padding-bottom: env(safe-area-inset-bottom, 0);
		transition: transform 280ms cubic-bezier(0.32, 0.72, 0, 1);
		touch-action: none;
	}

	.sheet.dragging {
		transition: none;
	}

	.sheet.hidden-retracted {
		box-shadow: none;
	}

	.peek-wrap {
		flex: 0 0 auto;
	}

	.handle {
		display: grid;
		place-items: center;
		width: 100%;
		padding: 7px 0 3px;
		border: none;
		background: none;
		cursor: grab;
		touch-action: none;
	}

	.grip-bar {
		width: 38px;
		height: 4px;
		border-radius: 99px;
		background: color-mix(in srgb, var(--sub-color) 70%, transparent);
	}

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

	.body {
		flex: 1 1 auto;
		min-height: 0;
		overflow-y: auto;
		-webkit-overflow-scrolling: touch;
		touch-action: pan-y;
		display: flex;
		flex-direction: column;
	}

	.body.locked {
		overflow-y: hidden;
	}

	.report-slot {
		display: flex;
		flex-direction: column;
		flex: 1 1 auto;
		min-height: 0;
	}

	.key-slot {
		padding: 0 12px 12px;
	}

	.commit-slot {
		flex: 0 0 auto;
	}
</style>
