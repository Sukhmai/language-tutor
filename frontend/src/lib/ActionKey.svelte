<script lang="ts">
	// A floating legend in the reader's left margin. It maps each of the four
	// reader gestures (hover, click, drag, ▶ seek) to the mark it produces, and
	// keys the five mastery-tier underline weights to their names. Not prose --
	// each sample is the real treatment from HoverToken.svelte / .seek-gutter,
	// so the legend can't drift from what the passage actually renders.
	//
	// Opens by default on a user's first analyzed text, collapses to a bare "?"
	// once dismissed, and remembers the choice (see actionKeyPref.ts). The mount
	// site (TextProgress.svelte) already gates on `analyzed && tokens > 0`, so
	// there's no `analyzed` prop here.
	//
	// Placement: a full-height invisible anchor pinned to the column's left
	// edge (`right: 100%` -> viewport-independent, always clear of the text),
	// carrying a `position: sticky` inner box so the card floats down the page
	// with the video embed instead of scrolling away.

	import { m } from '$lib/paraglide/messages.js';
	import { statusLabel, statusUnderlineOpacity } from '$lib/wordLabels';
	import { readActionKeyOpen, writeActionKeyOpen } from '$lib/actionKeyPref';

	// variant 'sheet': mounted inside the mobile study sheet's full detent, so
	// the floating left-gutter anchor is dropped and the card sits in flow.
	let {
		hasVideo = false,
		variant = 'float'
	}: { hasVideo?: boolean; variant?: 'float' | 'sheet' } = $props();

	let open = $state(readActionKeyOpen());

	$effect(() => {
		writeActionKeyOpen(open);
	});

	// Weakest -> strongest, matching VocabRail / ReviewForecast.
	const tiers = ['new', 'learning', 'familiar', 'strong', 'known'] as const;

	function onKeydown(event: KeyboardEvent) {
		if (event.key === 'Escape') {
			open = false;
		}
	}
</script>

<!-- svelte-ignore a11y_no_static_element_interactions -->
<div class="action-key-anchor" class:sheet={variant === 'sheet'} data-selection-ui onkeydown={onKeydown}>
	<div class="action-key-sticky">
		{#if open}
			<div class="action-key">
				<div class="header">
					<p class="eyebrow">{m.actionKeyTitle()}</p>
					<button
						type="button"
						class="dismiss"
						aria-label={m.actionKeyHideLabel()}
						onclick={() => (open = false)}
					>
						×
					</button>
				</div>

				<div class="rows">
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
					{#if hasVideo}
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

<style>
	/* Invisible column pinned to the reading column's left edge and as tall as
	   the reading column, so the sticky child has the full article to float
	   through. `right: 100%` keeps it entirely in the gutter regardless of how
	   wide that gutter is; the anchor never intercepts pointer events. */
	.action-key-anchor {
		position: absolute;
		/* Match <main>'s padding-top so the card's resting position lines up
		   with the first content element (the video embed / the eyebrow),
		   rather than the padding box edge 4rem above it. */
		top: 4rem;
		bottom: 0;
		right: calc(100% + 16px);
		width: 212px;
		z-index: 20;
		pointer-events: none;
	}

	.action-key-sticky {
		position: sticky;
		top: 1rem;
		pointer-events: auto;
	}

	.action-key {
		width: 212px;
		padding: 12px;
		background: var(--sub-alt-color);
		border: 1px solid var(--sub-color);
		border-radius: 5px;
		box-shadow: 0 10px 28px color-mix(in srgb, var(--text-color) 22%, transparent);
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
		font: 11px var(--font-mono);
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
		font-size: 9.5px;
		letter-spacing: 0.12em;
		text-transform: uppercase;
		color: var(--sub-color);
	}

	.dismiss {
		padding: 0;
		border: none;
		background: none;
		color: var(--sub-color);
		font-size: 14px;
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

	.row-play {
		align-items: center;
	}

	.sample {
		font-family: var(--font-body);
		font-size: 13.5px;
		color: var(--text-color);
	}

	.sample-tier {
		font-size: 13px;
	}

	.sample-hover {
		text-decoration: underline;
		text-decoration-thickness: 2px;
		text-underline-offset: 3px;
		text-decoration-color: var(--main-color);
	}

	.sample-pooled {
		padding: 0 2px;
		border-radius: 2px;
		background: color-mix(in srgb, var(--tier-learning) 16%, transparent);
		box-shadow: 0 1px 0 color-mix(in srgb, var(--tier-learning) 60%, transparent);
	}

	.sample-selection {
		padding: 0 2px;
		border-radius: 2px;
		background: color-mix(in srgb, var(--main-color) 15%, transparent);
	}

	.ring {
		width: 19px;
		height: 19px;
		display: grid;
		place-items: center;
		font-size: 7.5px;
		color: var(--main-color);
		border: 1px solid var(--main-color);
		border-radius: 50%;
	}

	.label {
		font-family: var(--font-mono);
		font-size: 9px;
		letter-spacing: 0.06em;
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

	/* Narrower than this, the left gutter can't hold a 212px card clear of the
	   text, so the card drops into normal flow above the passage instead of
	   floating. */
	@media (max-width: 1550px) {
		.action-key-anchor {
			position: static;
			width: auto;
		}

		.action-key-sticky {
			position: static;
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
	}

	.action-key-anchor.sheet .action-key {
		width: 100%;
		box-shadow: none;
		margin-bottom: 0;
	}
</style>
