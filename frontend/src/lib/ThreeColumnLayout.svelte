<script lang="ts">
	import { afterNavigate } from '$app/navigation';
	import { mobile } from '$lib/mobile.svelte';
	import { tick } from 'svelte';
	import type { Snippet } from 'svelte';

	let {
		left,
		right,
		children,
		mobileLabel,
		mobileMenuLabel = 'Open menu',
		mobileRightLabel = mobileLabel,
		mobileAction,
		mobilePanel
	}: {
		left: Snippet;
		right: Snippet;
		children: Snippet;
		mobileLabel: string;
		mobileMenuLabel?: string;
		mobileRightLabel?: string;
		mobileAction?: Snippet;
		mobilePanel?: Snippet;
	} = $props();

	let drawerOpen = $state(false);
	let rightOpen = $state(false);
	let drawerEl: HTMLElement | undefined = $state();
	const useDefaultMobilePanel = $derived(mobilePanel === undefined);

	async function openDrawer() {
		drawerOpen = true;
		await tick();
		drawerEl?.focus();
	}

	function closeDrawer() {
		drawerOpen = false;
	}

	function onWindowKeydown(event: KeyboardEvent) {
		if (event.key !== 'Escape') return;
		if (drawerOpen) closeDrawer();
		else if (rightOpen) rightOpen = false;
	}

	// A selected item normally navigates before the drawer transition ends.
	// Reset locally so every route using this shell gets the same behaviour.
	afterNavigate(() => {
		closeDrawer();
		rightOpen = false;
	});

	$effect(() => {
		if (!mobile.active && drawerOpen) closeDrawer();
	});

	let edgeStartX = 0;
	let edgeStartY = 0;
	let edgeTracking = false;

	function onEdgeDown(event: PointerEvent) {
		if (drawerOpen) return;
		edgeTracking = true;
		edgeStartX = event.clientX;
		edgeStartY = event.clientY;
	}

	function onEdgeMove(event: PointerEvent) {
		if (!edgeTracking) return;
		const dx = event.clientX - edgeStartX;
		const dy = Math.abs(event.clientY - edgeStartY);
		if (dx > 40 && dx > dy) {
			edgeTracking = false;
			void openDrawer();
		}
	}

	function stopEdgeTracking() {
		edgeTracking = false;
	}
</script>

<svelte:window onkeydown={onWindowKeydown} />

<header class="mobile-bar">
	<button
		type="button"
		class="menu"
		aria-label={mobileMenuLabel}
		aria-expanded={drawerOpen}
		aria-controls="mobile-layout-drawer"
		onclick={openDrawer}
	>
		<svg width="18" height="18" viewBox="0 0 16 16" aria-hidden="true">
			<path
				d="M2.5 3.5 H13.5 M2.5 8 H13.5 M2.5 12.5 H13.5"
				stroke="currentColor"
				stroke-width="1.3"
				stroke-linecap="round"
				fill="none"
			/>
		</svg>
	</button>
	<span class="mobile-label">{mobileLabel}</span>
	{#if mobileAction}{@render mobileAction()}{/if}
</header>

{#if !drawerOpen}
	<div
		class="edge-catch"
		role="presentation"
		onpointerdown={onEdgeDown}
		onpointermove={onEdgeMove}
		onpointerup={stopEdgeTracking}
		onpointercancel={stopEdgeTracking}
	></div>
{/if}

<div class="drawer-scrim" class:open={drawerOpen} role="presentation" onclick={closeDrawer}></div>

<!-- The same left-slot instance is a desktop column and a mobile drawer.
     Stateful rails (search, pagination, scroll position) are never duplicated. -->
<div class="three-column-layout" class:has-default-mobile-panel={useDefaultMobilePanel}>
	<div
		bind:this={drawerEl}
		id="mobile-layout-drawer"
		class="left-slot"
		class:open={drawerOpen}
		inert={mobile.active && !drawerOpen ? true : undefined}
		tabindex="-1"
	>
		{@render left()}
	</div>
	{@render children()}
	<div
		class="right-slot"
		class:default-mobile-panel={useDefaultMobilePanel}
		class:open={rightOpen}
	>
		{#if useDefaultMobilePanel}
			<button
				type="button"
				class="mobile-panel-handle"
				aria-label={mobileRightLabel}
				aria-expanded={rightOpen}
				onclick={() => (rightOpen = !rightOpen)}
			>
				<span class="grip" aria-hidden="true"></span>
				<span>{mobileRightLabel}</span>
			</button>
		{/if}
		<div class="right-content">{@render right()}</div>
	</div>
</div>

{#if mobile.active && useDefaultMobilePanel && rightOpen}
	<button
		type="button"
		class="panel-scrim"
		aria-label={`Close ${mobileRightLabel}`}
		onclick={() => (rightOpen = false)}
	></button>
{/if}

{#if mobile.active && mobilePanel}{@render mobilePanel()}{/if}

<style>
	.three-column-layout {
		/* The navigation rail is part of the shared shell, so switching
		   workspace modes never moves the centre column horizontally. */
		--left-rail-width: 16.75rem;
		display: flex;
		align-items: flex-start;
		width: 100%;
		margin: 0 auto;
	}

	.left-slot,
	.right-slot,
	.right-content {
		display: contents;
	}

	.mobile-bar,
	.edge-catch,
	.drawer-scrim,
	.mobile-panel-handle {
		display: none;
	}

	@media (max-width: 700px) {
		.three-column-layout {
			flex-direction: column;
			padding-top: calc(44px + env(safe-area-inset-top, 0));
		}

		.three-column-layout.has-default-mobile-panel {
			padding-bottom: calc(54px + env(safe-area-inset-bottom, 0));
		}

		.mobile-bar {
			position: fixed;
			top: env(safe-area-inset-top, 0);
			left: 0;
			right: 0;
			z-index: 25;
			display: flex;
			align-items: center;
			gap: 10px;
			height: 44px;
			padding: 0 18px;
			background: var(--bg-color);
			border-bottom: 1px solid color-mix(in srgb, var(--sub-color) 55%, transparent);
		}

		.menu {
			display: grid;
			place-items: center;
			width: 44px;
			height: 44px;
			margin-left: -10px;
			border: none;
			background: none;
			color: var(--text-color);
			cursor: pointer;
		}

		.mobile-label {
			flex: 1 1 auto;
			min-width: 0;
			overflow: hidden;
			text-overflow: ellipsis;
			white-space: nowrap;
			font-family: var(--font-mono);
			font-size: 10px;
			letter-spacing: 0.12em;
			text-transform: uppercase;
			color: var(--sub-color);
		}

		.edge-catch {
			position: fixed;
			left: 0;
			top: 44px;
			bottom: 0;
			z-index: 18;
			display: block;
			width: 20px;
			touch-action: pan-y;
		}

		.drawer-scrim {
			position: fixed;
			inset: 0;
			z-index: 30;
			display: block;
			background: color-mix(in srgb, var(--bg-color) 78%, transparent);
			opacity: 0;
			pointer-events: none;
			transition: opacity 240ms ease;
		}

		.drawer-scrim.open {
			opacity: 1;
			pointer-events: auto;
		}

		.left-slot {
			--mobile-rail-list-max-height: none;
			--mobile-rail-list-overflow: visible;
			position: fixed;
			top: 0;
			bottom: 0;
			left: 0;
			z-index: 31;
			display: block;
			width: min(300px, 77vw);
			padding: calc(2rem + env(safe-area-inset-top, 0)) 1rem 6rem 1.5rem;
			background: var(--sub-alt-color);
			border-right: 1px solid var(--sub-color);
			overflow-y: auto;
			transform: translateX(-100%);
			transition: transform 280ms cubic-bezier(0.32, 0.72, 0, 1);
		}

		.left-slot.open {
			transform: translateX(0);
		}

		/* Route rails retain their own desktop geometry. Inside the mobile drawer,
		   the shell owns height and scrolling so the same instance can be reused. */
		.left-slot > :global(*) {
			position: static;
			width: 100%;
			height: auto;
			min-height: 0;
			padding: 0;
			border: 0;
			background: transparent;
		}

		.panel-scrim {
			position: fixed;
			inset: 0;
			z-index: 19;
			border: 0;
			background: color-mix(in srgb, var(--bg-color) 72%, transparent);
		}

		.right-slot.default-mobile-panel {
			position: fixed;
			left: 0;
			right: 0;
			bottom: 0;
			z-index: 20;
			display: flex;
			height: min(72vh, 42rem);
			padding-bottom: env(safe-area-inset-bottom, 0);
			flex-direction: column;
			background: var(--sub-alt-color);
			border-top: 1px solid var(--sub-color);
			box-shadow: 0 -14px 36px color-mix(in srgb, var(--bg-color) 35%, transparent);
			transform: translateY(calc(100% - 54px - env(safe-area-inset-bottom, 0)));
			transition: transform 280ms cubic-bezier(0.32, 0.72, 0, 1);
		}

		.right-slot.default-mobile-panel .right-content {
			display: block;
			flex: 1 1 auto;
			min-height: 0;
			overflow-y: auto;
		}

		.right-slot.default-mobile-panel.open {
			transform: translateY(0);
		}

		.mobile-panel-handle {
			display: flex;
			align-items: center;
			justify-content: center;
			gap: 10px;
			width: 100%;
			height: 54px;
			flex: 0 0 54px;
			border: 0;
			background: transparent;
			color: var(--sub-color);
			font-family: var(--font-mono);
			font-size: 10px;
			letter-spacing: 0.1em;
			text-transform: uppercase;
			cursor: pointer;
		}

		.grip {
			width: 28px;
			height: 3px;
			border-radius: 999px;
			background: var(--sub-color);
			opacity: 0.65;
		}

		.right-slot.default-mobile-panel .right-content > :global(*) {
			position: static;
			width: 100%;
			height: 100%;
			min-height: 0;
			border: 0;
		}
	}

	@media (prefers-reduced-motion: reduce) {
		.drawer-scrim,
		.left-slot,
		.right-slot.default-mobile-panel {
			transition: none;
		}
	}
</style>
