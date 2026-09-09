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
	}

	$effect(() => {
		remeasure();
		void tick().then(remeasure);
		window.addEventListener('resize', remeasure);
		window.addEventListener('orientationchange', remeasure);
		// The peek slot's height changes with its content (a commit button
		// appears, a headline lands once analysis finishes); observe it rather
		// than making the caller signal every such change.
		const observed = peekWrapEl;
		const ro = observed ? new ResizeObserver(() => remeasure()) : null;
		if (observed && ro) ro.observe(observed);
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

<div class="scrim" class:visible={bodyOpen} onclick={scrimTap} role="presentation"></div>

<section
	bind:this={sheetEl}
	class="sheet"
	class:dragging={dragActive}
	class:hidden-retracted={detent === 'retracted'}
	data-bottom-sheet
	style="height: {SHEET_VH * 100}vh; transform: translateY({translateY}px)"
	aria-label={label ?? m.studyPanelLabel()}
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

		{@render peek()}
	</div>

	<div class="body" class:locked>
		{@render children()}
	</div>

	{#if footer}
		<div class="footer-slot">
			{@render footer()}
		</div>
	{/if}
</section>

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

	.scrim {
		position: fixed;
		inset: 0 0 var(--app-nav-mobile-height);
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
		bottom: var(--app-nav-mobile-height);
		z-index: 21;
		display: flex;
		flex-direction: column;
		background: var(--sub-alt-color);
		border-top: 1px solid var(--sub-color);
		border-radius: 16px 16px 0 0;
		box-shadow: 0 -14px 34px rgba(0, 0, 0, 0.16);
		padding-bottom: 0;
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
