<script lang="ts">
	// A legend for the reader's gestures. It maps each of the four reader
	// gestures (hover, click, drag, ▶ seek) to the mark it produces, and keys
	// the five mastery-tier underline weights to their names. Not prose -- each
	// sample is the real treatment from HoverToken.svelte / .seek-gutter, so the
	// legend can't drift from what the passage actually renders.
	//
	// Opens by default on a user's first analyzed text, collapses once dismissed,
	// and remembers the choice (see actionKeyPref.ts).
	//
	// Three placements, one card:
	//   'float'   (default) -- desktop: a full-height invisible anchor whose
	//             right edge sits just left of the reading column's content
	//             (the video / first paragraph), carrying a `position: sticky`
	//             inner box so the card floats down the page. Both the card and
	//             its collapsed "?" hug that right edge, so the card opens
	//             leftward into the gutter (and over the sidebar when the gutter
	//             is too narrow to hold it).
	//   'sheet'   -- mounted inside the mobile study sheet's full detent; the
	//             floating anchor is dropped and the card sits in flow.
	//   'popover' -- mobile: no left gutter exists, so the card is summoned from
	//             a "?" in the top bar (see +layout.svelte) and shown as a fixed
	//             panel anchored under it. Open/dismiss state is the shared
	//             `readerUi.actionKeyOpen`; `hasVideo` comes from readerUi too.

	import { m } from '$lib/paraglide/messages.js';
	import { statusLabel, statusUnderlineOpacity } from '$lib/wordLabels';
	import { readActionKeyOpen, writeActionKeyOpen } from '$lib/actionKeyPref';
	import { readerUi } from '$lib/readerUi.svelte';

	let {
		hasVideo = false,
		variant = 'float'
	}: { hasVideo?: boolean; variant?: 'float' | 'sheet' | 'popover' } = $props();

	const isPopover = $derived(variant === 'popover');

	// The gesture list differs by input model, not by placement: the desktop
	// gutter card ('float') documents hover / click / drag; the two mobile
	// mounts ('popover' now, 'sheet' reserved) document tap / hold / bookmark,
	// because on touch a plain tap is spent opening the sheet inspector
	// (HoverToken) and saving moves to the sheet's bookmark (GlossInspector).
	const isTouch = $derived(variant !== 'float');

	// float/sheet keep their own collapse state; popover defers to readerUi.
	let open = $state(readActionKeyOpen());

	$effect(() => {
		if (!isPopover) writeActionKeyOpen(open);
	});

	// popover: honour the saved "open" pref once each time a passage becomes
	// available (matches the desktop card's per-text default-open). `armed` is a
	// plain let so toggling it never re-runs the effect -- the effect only wakes
	// on a `keyAvailable` transition.
	let armed = true;
	$effect(() => {
		if (!isPopover) return;
		if (readerUi.keyAvailable && armed) {
			armed = false;
			if (readActionKeyOpen()) readerUi.setActionKeyOpen(true);
		} else if (!readerUi.keyAvailable) {
			armed = true;
		}
	});

	const showVideoRow = $derived(isPopover ? readerUi.keyHasVideo : hasVideo);

	// Weakest -> strongest, matching VocabRail / ReviewForecast.
	const tiers = ['new', 'learning', 'familiar', 'strong', 'known'] as const;

	function dismiss() {
		if (isPopover) {
			readerUi.setActionKeyOpen(false);
			writeActionKeyOpen(false); // stays collapsed on the next text, like desktop
		} else {
			open = false;
		}
	}

	function onKeydown(event: KeyboardEvent) {
		if (event.key === 'Escape') dismiss();
	}
</script>

{#snippet card()}
	<div class="action-key">
		<div class="header">
			<p class="eyebrow">{m.actionKeyTitle()}</p>
			<button
				type="button"
				class="dismiss"
				aria-label={m.actionKeyHideLabel()}
				onclick={dismiss}
			>
				×
			</button>
		</div>

		<div class="rows">
			{#if isTouch}
				<div class="row">
					<span class="sample sample-inspected">{m.actionKeySampleWord()}</span>
					<span class="label">{m.actionKeyTapLabel()}</span>
				</div>
				<div class="row">
					<span class="sample sample-selection">{m.actionKeySampleWords()}</span>
					<span class="label">{m.actionKeyHoldLabel()}</span>
				</div>
				<div class="row row-icon">
					<span class="bookmark" aria-hidden="true">
						<svg viewBox="0 0 24 24" width="15" height="15">
							<path
								d="M6 2.5a1.5 1.5 0 0 0-1.5 1.5v17.5l7.5-5 7.5 5V4a1.5 1.5 0 0 0-1.5-1.5H6z"
								fill="none"
								stroke="var(--tier-learning)"
								stroke-width="1.5"
								stroke-linejoin="round"
							/>
						</svg>
					</span>
					<span class="label label-pooled">{m.actionKeySaveLabel()}</span>
				</div>
			{:else}
				<div class="row">
					<span class="sample sample-hover">{m.actionKeySampleWord()}</span>
					<span class="label">{m.actionKeyHoverLabel()}</span>
				</div>
				<div class="row">
					<span class="sample sample-pooled">{m.actionKeySampleWord()}</span>
					<span class="label label-pooled">{m.actionKeyClickLabel()}</span>
				</div>
				<div class="row">
					<span class="sample sample-selection">{m.actionKeySampleWords()}</span>
					<span class="label">{m.actionKeyDragLabel()}</span>
				</div>
			{/if}
			{#if showVideoRow}
				<div class="row row-play">
					<span class="ring" aria-hidden="true">▶</span>
					<span class="label">{m.actionKeyPlayLabel()}</span>
				</div>
			{/if}
		</div>

		<div class="marks">
			<p class="eyebrow">{m.actionKeyMarksTitle()}</p>
			{#each tiers as tier (tier)}
				{@const opacity = statusUnderlineOpacity(tier)}
				<div class="row">
					<span
						class="sample sample-tier"
						style={opacity > 0
							? `text-decoration: underline; text-decoration-thickness: 2px; text-underline-offset: 3px; text-decoration-color: color-mix(in srgb, var(--sub-color) ${opacity * 100}%, transparent);`
							: ''}
					>
						{m.actionKeyTierSample()}
					</span>
					<span class="label">
						{tier === 'known'
							? `${statusLabel('known')} · ${m.actionKeyNoMark()}`
							: statusLabel(tier)}
					</span>
				</div>
			{/each}
		</div>
	</div>
{/snippet}

{#if isPopover}
	{#if readerUi.actionKeyOpen}
		<!-- Escape / the card's × dismiss too; the backdrop is a pointer-only convenience. -->
		<!-- svelte-ignore a11y_no_static_element_interactions, a11y_click_events_have_key_events -->
		<div class="popover-backdrop" data-selection-ui onclick={dismiss}></div>
		<!-- svelte-ignore a11y_no_noninteractive_element_interactions -->
		<div
			class="popover"
			data-selection-ui
			role="dialog"
			aria-label={m.actionKeyTitle()}
			tabindex="-1"
			onkeydown={onKeydown}
		>
			{@render card()}
		</div>
	{/if}
{:else}
	<!-- svelte-ignore a11y_no_static_element_interactions -->
	<div
		class="action-key-anchor"
		class:sheet={variant === 'sheet'}
		data-selection-ui
		onkeydown={onKeydown}
	>
		<div class="action-key-sticky">
			{#if open}
				{@render card()}
			{:else}
				<button
					type="button"
					class="action-key-toggle"
					aria-label={m.actionKeyExpandLabel()}
					onclick={() => (open = true)}
				>
					?
				</button>
			{/if}
		</div>
	</div>
{/if}

<style>
	/* Invisible column as tall as the reading column, so the sticky child has
	   the full article to float through. Its right edge is pinned 12px left of
	   <main>'s content box (`100%` is the padding box; the 1.5rem is <main>'s
	   side padding), i.e. just left of the video / passage, and the contents
	   are right-aligned so the "?" and the card share that edge and the card
	   opens leftward. The anchor never intercepts pointer events. */
	.action-key-anchor {
		position: absolute;
		/* Match <main>'s padding-top so the card's resting position lines up
		   with the first content element (the video embed / the eyebrow),
		   rather than the padding box edge 4rem above it. */
		top: 4rem;
		bottom: 0;
		right: calc(100% - 1.5rem + 12px);
		width: 212px;
		z-index: 20;
		pointer-events: none;
	}

	.action-key-sticky {
		position: sticky;
		top: 1rem;
		display: flex;
		justify-content: flex-end;
	}

	.action-key-sticky > * {
		pointer-events: auto;
	}

	.action-key {
		width: 212px;
		padding: 12px;
		background: var(--sub-alt-color);
		border: 1px solid var(--sub-color);
		border-radius: var(--radius-sm);
		box-shadow: var(--elev-popover);
		display: flex;
		flex-direction: column;
		gap: 10px;
		animation: action-key-in 120ms ease;
	}

	.action-key-toggle {
		width: 26px;
		height: 26px;
		display: grid;
		place-items: center;
		padding: 0;
		border: 1px solid var(--sub-color);
		border-radius: 50%;
		background: var(--sub-alt-color);
		color: var(--sub-color);
		font-family: var(--font-mono);
		font-size: var(--text-label-md);
		cursor: pointer;
		animation: action-key-in 120ms ease;
	}

	@keyframes action-key-in {
		from {
			opacity: 0;
			transform: translateY(4px);
		}
		to {
			opacity: 1;
			transform: translateY(0);
		}
	}

	.header {
		display: flex;
		align-items: center;
		justify-content: space-between;
		gap: 8px;
	}

	.eyebrow {
		margin: 0;
		font-family: var(--font-mono);
		font-size: var(--text-label-sm);
		letter-spacing: var(--tracking-label);
		text-transform: uppercase;
		color: var(--sub-color);
	}

	.dismiss {
		padding: 0;
		border: none;
		background: none;
		color: var(--sub-color);
		font-size: var(--text-body-md);
		line-height: 1;
		cursor: pointer;
	}

	.rows,
	.marks {
		display: flex;
		flex-direction: column;
		gap: 7px;
	}

	.marks {
		padding-top: 10px;
		border-top: 1px solid color-mix(in srgb, var(--sub-color) 30%, transparent);
	}

	.row {
		display: flex;
		align-items: baseline;
		justify-content: space-between;
		gap: 10px;
	}

	.row-play,
	.row-icon {
		align-items: center;
	}

	.sample {
		font-family: var(--font-body);
		font-size: var(--text-body-md);
		color: var(--text-color);
	}

	.sample-tier {
		font-size: var(--text-body-sm);
	}

	.sample-hover {
		text-decoration: underline;
		text-decoration-thickness: 2px;
		text-underline-offset: 3px;
		text-decoration-color: var(--main-color);
	}

	/* The ring a tapped word wears on mobile (mirrors HoverToken .inspected). */
	.sample-inspected {
		border-radius: var(--radius-xs);
		box-shadow: 0 0 0 2px var(--main-color);
	}

	.sample-pooled {
		padding: 0 2px;
		border-radius: var(--radius-xs);
		background: color-mix(in srgb, var(--tier-learning) 16%, transparent);
		box-shadow: 0 1px 0 color-mix(in srgb, var(--tier-learning) 60%, transparent);
	}

	.sample-selection {
		padding: 0 2px;
		border-radius: var(--radius-xs);
		background: color-mix(in srgb, var(--main-color) 15%, transparent);
	}

	.ring {
		width: 19px;
		height: 19px;
		display: grid;
		place-items: center;
		font-size: var(--text-label-sm);
		color: var(--main-color);
		border: 1px solid var(--main-color);
		border-radius: 50%;
	}

	/* The sheet's save toggle, shown at rest (mirrors GlossInspector .save-icon). */
	.bookmark {
		display: grid;
		place-items: center;
		flex: 0 0 auto;
	}

	.label {
		font-family: var(--font-mono);
		font-size: var(--text-label-sm);
		letter-spacing: var(--tracking-label);
		text-transform: uppercase;
		color: var(--sub-color);
		white-space: nowrap;
	}

	.label-pooled {
		color: var(--tier-learning);
	}

	@media (prefers-reduced-motion: reduce) {
		.action-key,
		.action-key-toggle {
			animation-name: action-key-fade;
		}
	}

	@keyframes action-key-fade {
		from {
			opacity: 0;
		}
		to {
			opacity: 1;
		}
	}

	/* The pinned "?" only needs ~38px of gutter (sidebar 268px + column 640px +
	   2 x 38px ~ 984px); the open card may overlap the sidebar below ~1350px,
	   which is fine for a popover. Narrower than this there's no gutter to pin
	   to, so the card drops into normal flow above the passage instead. */
	@media (max-width: 1023px) {
		.action-key-anchor {
			position: static;
			width: auto;
		}

		.action-key-sticky {
			position: static;
			display: block;
		}

		.action-key,
		.action-key-toggle {
			margin-bottom: 24px;
		}

		.action-key {
			width: 100%;
			box-shadow: none;
		}
	}

	/* Sheet variant: same in-flow treatment, at any width, no bottom margin. */
	.action-key-anchor.sheet,
	.action-key-anchor.sheet .action-key-sticky {
		position: static;
		width: auto;
		display: block;
	}

	.action-key-anchor.sheet .action-key {
		width: 100%;
		box-shadow: none;
		margin-bottom: 0;
	}

	/* Popover variant: a fixed panel hanging off the top bar's `?`. Sits above
	   the bottom sheet (z-index 21) and the top bar (25) but below the nav
	   drawer (30). The backdrop starts below the bar so the bar -- including the
	   `?` toggle itself -- stays live for a second tap to close. */
	.popover-backdrop {
		position: fixed;
		left: 0;
		right: 0;
		bottom: 0;
		top: calc(44px + env(safe-area-inset-top, 0));
		z-index: 26;
	}

	.popover {
		position: fixed;
		top: calc(44px + env(safe-area-inset-top, 0) + 8px);
		right: 12px;
		left: 12px;
		margin-left: auto;
		max-width: 260px;
		max-height: calc(100dvh - 44px - env(safe-area-inset-top, 0) - 24px);
		overflow-y: auto;
		z-index: 27;
		border-radius: var(--radius-sm);
		animation: popover-in 120ms ease;
	}

	.popover .action-key {
		width: 100%;
	}

	@keyframes popover-in {
		from {
			opacity: 0;
			transform: translateY(-6px);
		}
		to {
			opacity: 1;
			transform: translateY(0);
		}
	}

	@media (prefers-reduced-motion: reduce) {
		.popover {
			animation-name: action-key-fade;
		}
	}
</style>
