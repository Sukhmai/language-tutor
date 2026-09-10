<script lang="ts">
	// Generic mobile bottom sheet: the drag/snap engine and detent-aware chrome,
	// nothing route-specific. Callers supply the content as snippets --
	//   peek     always visible beside the grip (the retracted hairline aside)
	//   children the scrolling body
	//   footer   pinned above the safe-area inset (optional)
	//   hairline shown INSTEAD of the sheet at the `retracted` detent (optional)
	// Detent state is controlled: the caller owns it and passes `detent` +
	// `onDetent`. ReaderStudySheet wires it to the `readerUi` singleton (so
	// TextProgress / HoverToken can read the sheet height); vocab/+layout wires
	// it to plain component state.

	import { tick, type Snippet } from 'svelte';
	import { m } from '$lib/paraglide/messages.js';
	import { DETENT_ORDER, type SheetDetent } from '$lib/readerUi.svelte';
	import SheetShell from '$lib/SheetShell.svelte';

	let {
		detent,
		onDetent,
		onHeight,
		minDetent = 'peek',
		locked = false,
		label,
		peek,
		children,
		footer,
		hairline
	}: {
		detent: SheetDetent;
		onDetent: (d: SheetDetent) => void;
		onHeight?: (px: number) => void;
		/** Drag and the arrow keys never settle below this detent. */
		minDetent?: SheetDetent;
		/** Freeze body scroll and the handle drag (e.g. a chip drag is live). */
		locked?: boolean;
		label?: string;
		peek: Snippet;
		children: Snippet;
		footer?: Snippet;
		hairline?: Snippet;
	} = $props();

	const bodyOpen = $derived(detent === 'half' || detent === 'full');

	// --- geometry ----------------------------------------------------------
	const SHEET_VH = 0.88;
	const HALF_VH = 0.41;
	const SNAP_DETENTS: SheetDetent[] = ['full', 'half', 'peek'];

	let viewportH = $state(0);
	let peekVisiblePx = $state(150); // measured: handle + peek block, incl. safe-area
	let footerPx = $state(0); // measured: pinned footer slot, 0 when absent
	let sheetEl: HTMLElement | undefined = $state();
	let peekWrapEl: HTMLElement | undefined = $state();
	let footerEl: HTMLElement | undefined = $state();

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

	// The sheet element is always SHEET_VH tall and slid down to make a detent,
	// so at 'half'/'peek' the body's own box extends below the viewport fold and
	// its overflow scrollport bottom is unreachable. Cap the body to the part
	// that's actually on screen (visible sheet height minus the fixed chrome) so
	// it can scroll to its end. Left uncapped while dragging and at 'full', where
	// the box already ends at the viewport edge.
	const bodyMaxPx = $derived.by(() => {
		if (dragActive || detent === 'full') return 0;
		const cap = visibleHeightFor(detent) - peekVisiblePx - footerPx;
		return cap > 0 ? cap : 0;
	});

	// Keep the sheet parked on the settled detent whenever a drag isn't
	// driving it (the caller moves `detent` for scroll-retract, pins, inspect).
	$effect(() => {
		if (dragActive) return;
		translateY = translateYFor(detent);
		onHeight?.(visibleHeightFor(detent));
	});

	// --- measure viewport + peek height ----------------------------------
	function remeasure() {
		viewportH = window.innerHeight;
		if (peekWrapEl) peekVisiblePx = peekWrapEl.offsetHeight;
		footerPx = footerEl?.offsetHeight ?? 0;
	}

	$effect(() => {
		remeasure();
		void tick().then(remeasure);
		window.addEventListener('resize', remeasure);
		window.addEventListener('orientationchange', remeasure);
		// The peek and footer slots change height with their content (a commit
		// button appears, a headline lands once analysis finishes); observe them
		// rather than making the caller signal every such change.
		const ro = new ResizeObserver(() => remeasure());
		if (peekWrapEl) ro.observe(peekWrapEl);
		if (footerEl) ro.observe(footerEl);
		return () => {
			window.removeEventListener('resize', remeasure);
			window.removeEventListener('orientationchange', remeasure);
			ro?.disconnect();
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
		if (locked) return;
		(event.currentTarget as HTMLElement).setPointerCapture(event.pointerId);
		dragActive = true;
		dragStartY = event.clientY;
		dragStartTranslate = translateY;
		dragStartDetent = detent === 'retracted' ? minDetent : detent;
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
		let best: SheetDetent = minDetent;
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
		onDetent(target);
	}

	function stepDetent(dir: 1 | -1) {
		const floor = Math.max(1, DETENT_ORDER.indexOf(minDetent));
		const idx = DETENT_ORDER.indexOf(detent);
		const next = Math.min(DETENT_ORDER.length - 1, Math.max(floor, idx + dir));
		onDetent(DETENT_ORDER[next]);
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
		onDetent(minDetent);
	}
</script>

{#if detent === 'retracted' && hairline}
	<!-- The bare page: only the caller's hairline, pinned to the bottom edge. -->
	<div class="hairline" aria-hidden="true">{@render hairline()}</div>
{/if}

<SheetShell
	bind:sheetEl
	bind:peekWrapEl
	label={label ?? m.studyPanelLabel()}
	scrimVisible={bodyOpen}
	onScrimClick={scrimTap}
	dataBottomSheet
	motion="detent"
	dragging={dragActive}
	flat={detent === 'retracted'}
	sheetStyle="height: {SHEET_VH * 100}vh; transform: translateY({translateY}px)"
	gripInteractive
	gripLabel={m.sheetHandleLabel()}
	gripExpanded={detent === 'full'}
	onGripPointerdown={onHandleDown}
	onGripPointermove={onHandleMove}
	onGripPointerup={onHandleUp}
	onGripPointercancel={onHandleUp}
	onGripKeydown={onHandleKeydown}
>
	{#snippet header()}
		{@render peek()}
	{/snippet}

	<div
		class="body"
		class:locked
		style:max-height={bodyMaxPx ? `${bodyMaxPx}px` : null}
	>
		{@render children()}
	</div>

	{#if footer}
		<div bind:this={footerEl} class="footer-slot">
			{@render footer()}
		</div>
	{/if}
</SheetShell>

<style>
	.hairline {
		position: fixed;
		left: 0;
		right: 0;
		bottom: var(--app-nav-mobile-height);
		z-index: 20;
		display: flex;
		height: 3px;
		overflow: hidden;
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

	.footer-slot {
		flex: 0 0 auto;
	}
</style>
