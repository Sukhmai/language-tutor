<script lang="ts">
	import { m } from '$lib/paraglide/messages.js';
	import AppNav from '$lib/AppNav.svelte';
	import PanelSignature from '$lib/PanelSignature.svelte';
	import StudySettings from '$lib/StudySettings.svelte';

	// Mirrors WordPanel's idle footprint on the practice route: shared right-rail
	// chrome only (study actions + settings). The route-specific readout that
	// used to live here (due count, 14-day forecast, feeding passages) was
	// removed -- it duplicated the hub's own centre-column content and carried
	// no information the learner needs in hand.
	let {
		hasAccount = false,
		inSheet = false
	}: {
		hasAccount?: boolean;
		// The non-sheet instance hides itself at the mobile breakpoint; the sheet
		// instance now renders nothing (the route supplies no mobilePanel).
		inSheet?: boolean;
	} = $props();
</script>

<aside class="practice-panel" class:in-sheet={inSheet} aria-label={m.practiceHubEyebrow()}>
	{#if !inSheet}
		<div class="app-nav"><AppNav variant="rail" /></div>
		<div class="body"></div>
		<div class="bottom">
			<PanelSignature />
			<StudySettings {hasAccount} />
		</div>
	{/if}
</aside>

<style>
	/* Same sticky full-height column measurement as WordPanel/StudyPanel, so
	   moving between practice, vocabulary and a thread never shifts the app's
	   right edge -- and no width-collapse breakpoint, matching those two. */
	.practice-panel {
		position: sticky;
		top: 0;
		display: flex;
		height: 100vh;
		flex: 0 0 19.75rem;
		/* See StudyPanel: keep min-width:auto from letting content beat the
		   fixed basis and widen the rail. */
		min-width: 0;
		flex-direction: column;
		border-left: 1px solid color-mix(in srgb, var(--sub-color) 50%, transparent);
		background: var(--sub-alt-color);
		overflow: visible;
	}

	/* Primary navigation, pinned above the panel body. Matches the .app-nav
	   wrapper in WordPanel / StudyPanel so every right rail carries it alike. */
	.app-nav {
		flex: 0 0 auto;
		padding: 1.25rem 1.125rem 0;
	}

	.body {
		flex: 1 1 auto;
		min-height: 0;
	}

	.bottom {
		flex: 0 0 auto;
	}

	.practice-panel.in-sheet {
		display: none;
	}

	@media (max-width: 700px) {
		.practice-panel:not(.in-sheet) {
			display: none;
		}
	}
</style>
