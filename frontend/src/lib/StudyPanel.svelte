<script lang="ts">
	import { m } from '$lib/paraglide/messages.js';
	import StudyActions from '$lib/StudyActions.svelte';
	import StudyPoolCommit from '$lib/StudyPoolCommit.svelte';
	import StudySettings from '$lib/StudySettings.svelte';
	import TextReport from '$lib/TextReport.svelte';

	let { dueCount = 0, hasAccount = false }: { dueCount?: number; hasAccount?: boolean } = $props();
</script>

<!-- data-study-panel is a positioning hook, not a style hook: HoverToken
     measures this element's left edge to keep word cards from sliding
     underneath the panel. -->
<aside class="study-panel" data-study-panel aria-label={m.studyPanelLabel()}>
	<StudyActions {dueCount} />
	<TextReport />
	<StudyPoolCommit />
	<StudySettings {hasAccount} />
</aside>

<style>
	.study-panel {
		position: sticky;
		top: 0;
		display: flex;
		/* height, not min-height: .layout is align-items: flex-start, and the
		   three-region flex only resolves (scrolling middle, pinned strip and
		   footer) against a definite height. */
		height: 100vh;
		flex: 0 0 19.75rem;
		flex-direction: column;
		border-left: 1px solid color-mix(in srgb, var(--sub-color) 50%, transparent);
		background: var(--sub-alt-color);
		/* Only the report region scrolls. The panel itself must not clip, or
		   the footer's upward-opening menus get cut off. */
		overflow: visible;
	}

	/* Narrow viewports collapse to the icon rail: the actions and settings
	   still have a home, the report doesn't fit and is dropped. CSS-only, so
	   there's no breakpoint state to mismatch between server and client. */
	@media (max-width: 1100px) {
		.study-panel {
			flex: 0 0 68px;
		}
	}

	/* Mobile: the panel becomes ThreeColumnLayout's supplied bottom sheet. The element
	   stays in the DOM (display:none, not removed) so [data-study-panel]
	   selectors in HoverToken / SelectionRibbon still resolve -- those effects
	   bail on mobile.active before measuring it. */
	@media (max-width: 700px) {
		.study-panel {
			display: none;
		}
	}
</style>
