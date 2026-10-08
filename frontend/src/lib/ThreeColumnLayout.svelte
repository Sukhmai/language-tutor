<script lang="ts">
	import { afterNavigate } from '$app/navigation';
	import { page } from '$app/state';
	import { captureAnalytics } from '$lib/analytics';
	import { mobile } from '$lib/mobile.svelte';
	import { m } from '$lib/paraglide/messages.js';
	import BrandMark from '$lib/BrandMark.svelte';
	import SettingsSheet from '$lib/SettingsSheet.svelte';
	import CourseSheet from '$lib/CourseSheet.svelte';
	import { activeCourse, type CourseState } from '$lib/course';
	import { languageDisplayName } from '$lib/languages';
	import { getLocale } from '$lib/paraglide/runtime.js';
	import { tick } from 'svelte';
	import type { Snippet } from 'svelte';

	let {
		left,
		right,
		children,
		mobileLabel,
		mobileMenuLabel = 'Open menu',
		brandMark = false,
		mobileAux,
		mobileAction,
		mobilePanel
	}: {
		left: Snippet;
		right: Snippet;
		children: Snippet;
		mobileLabel: string;
		mobileMenuLabel?: string;
		// Show the standalone brand mark in the mobile top bar, between the menu
		// button and the label. Only when the label is chrome (the sidebar
		// title) -- on the reader the label is the learner's own material and
		// the material owns the bar.
		brandMark?: boolean;
		// Small trailing control in the mobile top bar, between the label and
		// the action cluster (the reader uses it for the gesture-key `?`).
		mobileAux?: Snippet;
		mobileAction?: Snippet;
		// The mobile bottom sheet for this route (BottomSheet-based). When a
		// route supplies none, mobile simply has no bottom sheet -- the desktop
		// `right` column hides itself at the mobile breakpoint.
		mobilePanel?: Snippet;
	} = $props();

	let drawerOpen = $state(false);
	let drawerEl: HTMLElement | undefined = $state();
	let settingsOpen = $state(false);
	let settingsTriggerEl: HTMLButtonElement | undefined = $state();
	const hasAccount = $derived(Boolean(page.data.hasAccount));

	// The course crumb after the mobile brand mark ("/ Spanish ▾"). Only
	// offered when there is a choice to make; a single-course learner still
	// sees the course in the drawer's lockup.
	const courseState = $derived(page.data.course as CourseState | undefined);
	const showCourseCrumb = $derived(brandMark && (courseState?.courses.length ?? 0) > 1);
	let courseSheetOpen = $state(false);
	let courseTriggerEl: HTMLButtonElement | undefined = $state();

	async function closeCourseSheet() {
		if (!courseSheetOpen) return;
		courseSheetOpen = false;
		await tick();
		courseTriggerEl?.focus();
	}

	async function openDrawer() {
		drawerOpen = true;
		await tick();
		drawerEl?.focus();
	}

	function closeDrawer() {
		drawerOpen = false;
	}

	function openSettings() {
		settingsOpen = true;
		captureAnalytics('settings opened', {
			language: activeCourse().language,
			source: 'mobile_bar'
		});
	}

	async function closeSettings(restoreFocus = true) {
		if (!settingsOpen) return;
		settingsOpen = false;
		if (restoreFocus) {
			await tick();
			settingsTriggerEl?.focus();
		}
	}

	function onWindowKeydown(event: KeyboardEvent) {
		if (event.key === 'Escape' && drawerOpen) closeDrawer();
	}

	// A selected item normally navigates before the drawer transition ends.
	// Reset locally so every route using this shell gets the same behaviour.
	// Only a change of path counts as "going somewhere": rails rewrite the
	// query string for search/filter/sort (VocabRail, SetRail), and the learner
	// is still using the drawer then -- closing it would also drop focus from
	// the search input mid-word.
	afterNavigate(({ from, to }) => {
		if (from?.url.pathname !== to?.url.pathname) closeDrawer();
		void closeSettings(false);
	});

	$effect(() => {
		if (!mobile.active && drawerOpen) closeDrawer();
	});

	$effect(() => {
		if (!mobile.active && settingsOpen) void closeSettings(false);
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
	{#if brandMark}<BrandMark size={18} label="Amari" />{/if}
	{#if showCourseCrumb}
		<span class="course-sep" aria-hidden="true">/</span>
		<button
			bind:this={courseTriggerEl}
			type="button"
			class="course-trigger"
			aria-haspopup="dialog"
			aria-expanded={courseSheetOpen}
			aria-controls="mobile-course-sheet"
			aria-label={m.courseTriggerLabel({
				language: languageDisplayName(activeCourse().language, getLocale())
			})}
			onclick={() => (courseSheetOpen = true)}
		>
			<span class="course-name">{languageDisplayName(activeCourse().language, getLocale())}</span>
			<span class="course-chevron" aria-hidden="true">▾</span>
		</button>
	{/if}
	<span class="mobile-label">{mobileLabel}</span>
	{#if mobileAux}{@render mobileAux()}{/if}
	{#if mobileAction}{@render mobileAction()}{/if}
	<button
		bind:this={settingsTriggerEl}
		type="button"
		class="settings-trigger"
		aria-label={m.settingsOpenLabel()}
		aria-haspopup="dialog"
		aria-expanded={settingsOpen}
		aria-controls="mobile-settings-sheet"
		onclick={openSettings}
	>
		<span aria-hidden="true">⚙</span>
	</button>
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
<div class="three-column-layout" inert={settingsOpen ? true : undefined}>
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
	<div class="center-slot">
		{@render children()}
	</div>
	<div class="right-slot">
		{@render right()}
	</div>
</div>

{#if mobile.active}
	{#if mobilePanel}
		<div
			class="mobile-panel"
			class:settings-open={settingsOpen || courseSheetOpen}
			inert={settingsOpen || courseSheetOpen ? true : undefined}
		>
			{@render mobilePanel()}
		</div>
	{/if}
	<SettingsSheet open={settingsOpen} {hasAccount} onClose={() => void closeSettings()} />
	{#if courseState && showCourseCrumb}
		<CourseSheet
			open={courseSheetOpen}
			course={courseState}
			onClose={() => void closeCourseSheet()}
		/>
	{/if}
{/if}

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
	.right-slot {
		display: contents;
	}

	/* Real element (not display:contents) so the page it wraps is a normal
	   block, centred by its own `max-width; margin: 0 auto`, rather than a
	   flex item whose auto side-margins cancel align-stretch and let it size
	   to content -- which overflowed the viewport once stacked on mobile. */
	.center-slot {
		flex: 1 1 auto;
		min-width: 0;
	}

	.mobile-bar,
	.edge-catch,
	.drawer-scrim,
	.settings-trigger {
		display: none;
	}

	/* Keep the route-owned sheet mounted at its current detent, but prevent its
	   own translucent scrim from stacking beneath the modal settings scrim. */
	.mobile-panel.settings-open {
		visibility: hidden;
	}

	@media (max-width: 700px) {
		.three-column-layout {
			flex-direction: column;
			padding-top: calc(44px + env(safe-area-inset-top, 0));
		}

		/* Stacked, the cross axis is horizontal: pin the centre column to the
		   viewport so the page inside can't hold it open past screen width. */
		.center-slot {
			width: 100%;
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
			font-size: var(--text-label-sm);
			letter-spacing: var(--tracking-label);
			text-transform: uppercase;
			color: var(--sub-color);
		}

		/* "/ Spanish ▾": the desktop lockup trigger, compacted for the bar. */
		.course-sep {
			margin: 0 -4px;
			font-family: var(--font-display);
			font-size: var(--text-body);
			line-height: 1;
			color: var(--sub-color);
			transform: translateY(-0.1em);
		}

		.course-trigger {
			position: relative;
			flex: 0 1 auto;
			display: flex;
			align-items: center;
			gap: 4px;
			min-width: 0;
			margin: -4px 0 -4px -3px;
			padding: 4px 5px 4px 3px;
			border: none;
			border-radius: var(--radius-sm);
			background: color-mix(in srgb, var(--sub-alt-color) 70%, transparent);
			color: var(--text-color);
			cursor: pointer;
		}

		.course-trigger::after {
			position: absolute;
			inset: -6px -4px;
			content: '';
		}

		.course-trigger:focus-visible {
			outline: var(--focus-ring);
			outline-offset: var(--focus-offset);
		}

		.course-name {
			overflow: hidden;
			text-overflow: ellipsis;
			/* Italic Fraunces overhangs its advance box (and line-height: 1
			   crops ascenders), so the ellipsis clip would shave the glyphs. Pad
			   the clip box out to the ink, and cancel the padding with margins so
			   layout doesn't move. */
			padding: 0.12em 0.14em 0.12em 0.08em;
			margin: -0.12em -0.14em -0.12em -0.08em;
			white-space: nowrap;
			font-family: var(--font-display);
			font-style: italic;
			font-weight: 500;
			font-size: var(--text-body);
			line-height: 1;
			transform: translateY(-0.08em);
		}

		.course-chevron {
			flex: none;
			font-family: var(--font-mono);
			font-size: var(--text-label-sm);
			color: var(--main-color);
		}

		.settings-trigger {
			position: relative;
			flex: 0 0 auto;
			display: grid;
			place-items: center;
			width: 24px;
			height: 24px;
			padding: 0;
			border: 1px solid var(--sub-color);
			border-radius: 50%;
			background: var(--sub-alt-color);
			color: var(--sub-color);
			font-size: var(--text-label-md);
			line-height: 1;
			cursor: pointer;
		}

		.settings-trigger::after {
			position: absolute;
			inset: -10px;
			content: '';
		}

		.settings-trigger[aria-expanded='true'] {
			border-color: var(--main-color);
			color: var(--main-color);
		}

		.settings-trigger:focus-visible {
			outline: var(--focus-ring);
			outline-offset: var(--focus-offset);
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
			transition: transform 280ms var(--ease-sheet);
		}

		.left-slot.open {
			transform: translateX(0);
		}

		/* Route rails retain their own desktop geometry. Inside the mobile drawer,
		   the shell owns height, scrolling and chrome so the same instance can be
		   reused. `!important` because a rail's root rule is Svelte-scoped to a
		   single class + hash (0,0,2,0) and would otherwise out-specify this
		   reset -- rails must not draw their own border/background here, since the
		   drawer supplies both. */
		.left-slot > :global(*) {
			position: static !important;
			width: 100% !important;
			height: auto !important;
			min-height: 0 !important;
			padding: 0 !important;
			border: 0 !important;
			background: transparent !important;
		}
	}

	@media (prefers-reduced-motion: reduce) {
		.drawer-scrim,
		.left-slot {
			transition: none;
		}
	}
</style>
