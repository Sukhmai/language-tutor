<script lang="ts">
	import { m } from '$lib/paraglide/messages.js';
	import AppNav from '$lib/AppNav.svelte';
	import PanelSignature from '$lib/PanelSignature.svelte';
	import StudyPoolCommit from '$lib/StudyPoolCommit.svelte';
	import StudySettings from '$lib/StudySettings.svelte';
	import TextReport from '$lib/TextReport.svelte';
	import ExcerptCard from '$lib/ExcerptCard.svelte';
	import { excerptPanel } from '$lib/excerptState.svelte';
	import { mobile } from '$lib/mobile.svelte';

	let { hasAccount = false }: { hasAccount?: boolean } = $props();
</script>

<!-- data-study-panel is a positioning hook, not a style hook: HoverToken
     measures this element's left edge to keep word cards from sliding
     underneath the panel. -->
<aside class="study-panel" data-study-panel aria-label={m.studyPanelLabel()}>
	<div class="app-nav"><AppNav variant="rail" /></div>
	{#if excerptPanel.visible}
		<div class="excerpts"><ExcerptCard shortcut={!mobile.active} /></div>
	{/if}
	<TextReport />
	<StudyPoolCommit />
	<PanelSignature />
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
		/* A flex item's default min-width:auto lets its min-content width beat
		   the fixed basis -- a wide unbreakable descendant (e.g. a nowrap head
		   in a longer locale) would otherwise widen the rail and squeeze the
		   reader. Clamp to the basis; inner content wraps/scrolls instead. */
		min-width: 0;
		flex-direction: column;
		border-left: 1px solid color-mix(in srgb, var(--sub-color) 50%, transparent);
		background: var(--sub-alt-color);
		/* Only the report region scrolls. The panel itself must not clip, or
		   the footer's upward-opening menus get cut off. */
		overflow: visible;
	}

	/* Primary navigation, pinned above the scrolling report. Matches the
	   .app-nav wrapper in VocabRail / practice SetRail so all three rails
	   carry the nav the same way. */
	.app-nav {
		flex: 0 0 auto;
		padding: 1.25rem 1.125rem 0;
	}

	/* Above the report; scrolls on its own if the excerpt list runs long. */
	.excerpts {
		flex: 0 1 auto;
		min-height: 0;
		max-height: 55vh;
		overflow-y: auto;
		padding: 0 1.125rem 1rem;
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
