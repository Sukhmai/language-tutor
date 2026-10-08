<script lang="ts">
	// Pure presentational mobile-sheet shell: the scrim, the fixed
	// bottom-anchored panel, and the grip. No behaviour lives here -- no
	// drag, no detents, no focus trap, no scroll lock. It exists so the
	// *visual identity* of every bottom sheet in the app (radius, ground,
	// shadow, bottom anchor, grip, scrim) has a single definition and the
	// sheets can't drift apart.
	//
	// Two consumers, each supplying its own behaviour on top:
	//   BottomSheet    -- motion="detent": the drag/snap engine drives
	//                     `sheetStyle` (height + translateY) and `dragging`.
	//   SettingsSheet  -- motion="modal": `open` drives the slide/visibility;
	//                     the caller owns focus trap / inert / scroll lock.

	import type { Snippet } from 'svelte';
	import { sheetPresence } from '$lib/sheetPresence.svelte';
	// (shell: presentational only)

	let {
		// --- scrim ---
		scrimVisible = false,
		onScrimClick,
		scrimZIndex = 19,

		// --- sheet identity / a11y ---
		id,
		label,
		role = 'region',
		modal = false,
		ariaHidden = undefined,
		inert = false,
		zIndex = 21,
		dataBottomSheet = false,

		// --- motion ---
		motion = 'detent',
		/** motion="modal": open state drives the slide + visibility. */
		open = true,
		/** motion="detent": kill the transition while a drag is in flight. */
		dragging = false,
		/** Drop the shadow (BottomSheet's retracted detent). */
		flat = false,
		/** motion="detent": inline `height` + `transform` from the drag engine. */
		sheetStyle,

		// --- grip ---
		/** Render the grip as a <button> with the drag handlers below. */
		gripInteractive = false,
		gripLabel,
		gripExpanded,
		onGripPointerdown,
		onGripPointermove,
		onGripPointerup,
		onGripPointercancel,
		onGripKeydown,

		// --- sheet-level keydown (SettingsSheet's Tab trap) ---
		onSheetKeydown,

		// --- content ---
		header,
		children,

		sheetEl = $bindable(),
		peekWrapEl = $bindable()
	}: {
		scrimVisible?: boolean;
		onScrimClick: () => void;
		scrimZIndex?: number;
		id?: string;
		label: string;
		role?: 'region' | 'dialog';
		modal?: boolean;
		ariaHidden?: boolean;
		inert?: boolean;
		zIndex?: number;
		dataBottomSheet?: boolean;
		motion?: 'detent' | 'modal';
		open?: boolean;
		dragging?: boolean;
		flat?: boolean;
		sheetStyle?: string;
		gripInteractive?: boolean;
		gripLabel?: string;
		gripExpanded?: boolean;
		onGripPointerdown?: (event: PointerEvent) => void;
		onGripPointermove?: (event: PointerEvent) => void;
		onGripPointerup?: (event: PointerEvent) => void;
		onGripPointercancel?: (event: PointerEvent) => void;
		onGripKeydown?: (event: KeyboardEvent) => void;
		onSheetKeydown?: (event: KeyboardEvent) => void;
		header?: Snippet;
		children: Snippet;
		sheetEl?: HTMLElement;
		peekWrapEl?: HTMLElement;
	} = $props();

	// Tell floating UI (the account nudge) whether this sheet is covering the
	// bottom strip: a modal sheet while open, a detent sheet unless retracted.
	const occupying = $derived(motion === 'modal' ? open : !flat);
	$effect(() => {
		if (!occupying) return;
		return sheetPresence.acquire();
	});
</script>

<div
	class="scrim"
	class:visible={scrimVisible}
	style:z-index={scrimZIndex}
	onclick={onScrimClick}
	role="presentation"
></div>

<div
	bind:this={sheetEl}
	{id}
	class="sheet"
	class:motion-detent={motion === 'detent'}
	class:motion-modal={motion === 'modal'}
	class:open={motion === 'modal' && open}
	class:dragging
	class:flat
	style:z-index={zIndex}
	style={sheetStyle}
	role={role === 'dialog' ? 'dialog' : 'region'}
	aria-modal={modal ? 'true' : undefined}
	aria-label={label}
	aria-hidden={ariaHidden}
	{inert}
	data-bottom-sheet={dataBottomSheet ? '' : undefined}
	onkeydown={onSheetKeydown}
>
	<div bind:this={peekWrapEl} class="peek-wrap">
		{#if gripInteractive}
			<button
				type="button"
				class="handle interactive"
				aria-label={gripLabel}
				aria-expanded={gripExpanded}
				onpointerdown={onGripPointerdown}
				onpointermove={onGripPointermove}
				onpointerup={onGripPointerup}
				onpointercancel={onGripPointercancel}
				onkeydown={onGripKeydown}
			>
				<span class="grip-bar"></span>
			</button>
		{:else}
			<div class="handle" aria-hidden="true"><span class="grip-bar"></span></div>
		{/if}

		{#if header}{@render header()}{/if}
	</div>

	{@render children()}
</div>

<style>
	.scrim {
		position: fixed;
		inset: 0 0 var(--app-nav-mobile-height);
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
		display: flex;
		flex-direction: column;
		background: var(--sub-alt-color);
		border-top: 1px solid var(--sub-color);
		border-radius: var(--radius-sheet) var(--radius-sheet) 0 0;
		box-shadow: var(--elev-sheet);
		padding-bottom: 0;
	}

	/* motion="detent": the drag engine sets `height`/`transform` inline; this
	   just carries the ease and freezes it mid-drag. */
	.sheet.motion-detent {
		transition: transform 280ms var(--ease-sheet);
		touch-action: none;
	}

	.sheet.motion-detent.dragging {
		transition: none;
	}

	/* motion="modal": two states, slid away and up. `visibility` is stepped so
	   the off-screen sheet isn't a tab stop between animations. */
	.sheet.motion-modal {
		max-height: 88vh;
		transform: translateY(100%);
		visibility: hidden;
		transition:
			transform 280ms var(--ease-sheet),
			visibility 0s linear 280ms;
	}

	.sheet.motion-modal.open {
		transform: translateY(0);
		visibility: visible;
		transition:
			transform 280ms var(--ease-sheet),
			visibility 0s;
	}

	.sheet.flat {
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
	}

	.handle.interactive {
		border: none;
		background: none;
		cursor: grab;
		touch-action: none;
	}

	.grip-bar {
		width: 38px;
		height: 4px;
		border-radius: var(--radius-pill);
		background: color-mix(in srgb, var(--sub-color) 70%, transparent);
	}

	@media (prefers-reduced-motion: reduce) {
		.scrim,
		.sheet {
			transition: none;
		}
	}
</style>
