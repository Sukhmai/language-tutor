<script lang="ts">
	import { onDestroy } from 'svelte';
	import type { Token } from '$lib/gen/text/v1/text_pb';
	import {
		statusUnderlineOpacity
	} from '$lib/wordLabels';
	import { m } from '$lib/paraglide/messages.js';
	import { mobile } from '$lib/mobile.svelte';
	import { readerUi, type StageControl } from '$lib/readerUi.svelte';
	import { selection } from '$lib/selection.svelte';
	import { studyReport } from '$lib/studyReport.svelte';
	import { toggleSavedWord } from '$lib/saveWord';
	import { vocabularyKey } from '$lib/textReport';
	import WordCard from '$lib/WordCard.svelte';
	import MorphologyChip, { type MorphologyCategory } from '$lib/MorphologyChip.svelte';
	import StrengthChip from '$lib/StrengthChip.svelte';

	let {
		token,
		textId,
		savedSenses,
		anchorId = '',
		stage
	}: {
		token: Token;
		textId: string;
		savedSenses: Record<string, string>;
		anchorId?: string;
		/** Stage-instead-of-save mode: a click stages an unsaved word for the
		    screen to save later, and does nothing on a saved one. */
		stage?: StageControl;
	} = $props();

	const domId = $derived(anchorId || `token-${token.position}`);

	let active = $state(false);
	let wrapperEl: HTMLSpanElement | undefined = $state();
	let cardEl: HTMLDivElement | undefined = $state();
	let shift = $state(0);
	let saving = $state(false);
	let iconPop = $state(false);
	let confirmOpen = $state(false);
	let confirmButtonEl: HTMLButtonElement | undefined = $state();
	let inspectionTimer: ReturnType<typeof setTimeout> | undefined;
	let inspectionRecorded = false;
	function recordInspection() {
		if (inspectionRecorded || token.pos === 'PUNCT') return;
		inspectionRecorded = true;
		void fetch(`/api/text/${encodeURIComponent(textId)}/inspect`, {
			method: 'POST', headers: { 'Content-Type': 'application/json' },
			body: JSON.stringify({ position: token.position })
		});
	}
	// Keep the closed modal block adjacent to the token span below. A newline
	// between them becomes a rendered space, which would duplicate the gap
	// already preserved by buildSegments.

	// Read from the passage-wide saved-sense map (shared across every
	// HoverToken instance) rather than local state, so saving/unsaving one
	// meaning is reflected on its exact matching occurrences immediately.
	// Status is one of internal/review.MasteryTiers' names ("learning" |
	// "familiar" | "strong" | "known"), or "new"/undefined when unsaved.
	const status = $derived(savedSenses[vocabularyKey(token)]);
	const isSaved = $derived(status !== undefined);
	// Fades toward 0 as mastery climbs rather than switching off at a
	// single "known" cutoff -- see wordLabels.ts's STATUS_UNDERLINE_OPACITY.
	const staged = $derived(stage?.isStaged(vocabularyKey(token)) ?? false);
	// A staged word wears the pool tint instead of its mastery mark.
	const underlineOpacity = $derived(staged ? 0 : statusUnderlineOpacity(status));

	// Staged for the study panel's add pool but not committed yet. Transient
	// decoration, unlike the underline above -- so it must compose with it,
	// never replace it, and it uses background/box-shadow rather than
	// text-decoration-color, which hover/active/focus already own outright.
	const pooled = $derived(studyReport.isPooled(vocabularyKey(token)));
	const underDrag = $derived(studyReport.draggingKey === vocabularyKey(token));

	async function persistToggle(wasSaved: boolean) {
		saving = true;
		await toggleSavedWord({
			textId,
			token,
			savedSenses,
			wasSaved,
			onOptimistic: () => {
				iconPop = true;
				setTimeout(() => (iconPop = false), 220);
			}
		});
		saving = false;
	}

	async function activateToken(event: Event) {
		// The hover card lives inside this same wrapper (so its position
		// tracks the word), so a click anywhere in the read-only card would
		// otherwise bubble up as a click on the word itself.
		if (event.target !== wrapperEl) return;
		// The mouseup that ends a multi-word drag also lands here as a click;
		// the selection store flags it so it does not toggle a save.
		if (selection.suppressNextClick) {
			selection.suppressNextClick = false;
			return;
		}
		if (token.pos === 'PUNCT' || saving) return;

		// A narrow viewport always spends activation on inspection. The host
		// chooses the sheet (the full reader sheet or the generic app sheet), and
		// its dedicated bookmark is the only mobile save affordance. Desktop
		// activation deliberately retains the existing direct-save behaviour.
		if (mobile.active) {
			readerUi.inspect({ textId, position: token.position, token, savedSenses, stage });
			recordInspection();
			return;
		}

		if (stage) {
			if (!isSaved) stage.toggle(token);
			return;
		}

		if (isSaved) {
			confirmOpen = true;
			return;
		}

		await persistToggle(false);
	}

	function cancelUnsave() {
		confirmOpen = false;
		wrapperEl?.focus();
	}

	async function confirmUnsave() {
		if (!confirmOpen || saving) return;
		confirmOpen = false;
		wrapperEl?.focus();
		await persistToggle(true);
	}

	function handleWindowKeydown(event: KeyboardEvent) {
		if (confirmOpen && event.key === 'Escape') {
			event.preventDefault();
			cancelUnsave();
		}
	}

	$effect(() => {
		if (confirmOpen) confirmButtonEl?.focus();
	});

	type GlossPart = { category: MorphologyCategory; code: string };

	const glossParts = $derived(
		(
			[
				['pos', token.pos],
				['tense', token.tense],
				['mood', token.mood],
				['person', token.person],
				['number', token.number]
			] as const
		)
			.filter(([, code]) => code !== '')
			.map(([category, code]): GlossPart => ({ category, code }))
	);

	$effect(() => {
		// The card does not float on mobile (it lives in the sheet), and the
		// [data-study-panel] rail is display:none there so its rect would be
		// all-zeros and clamp every card hard left. Bail before measuring.
		if (mobile.active || !active || !wrapperEl || !cardEl) {
			shift = 0;
			return;
		}
		const wrapperRect = wrapperEl.getBoundingClientRect();
		const cardRect = cardEl.getBoundingClientRect();
		const center = wrapperRect.left + wrapperRect.width / 2;
		const cardLeft = center - cardRect.width / 2;
		const cardRight = center + cardRect.width / 2;
		const margin = 8;
		// The study panel occupies the right edge on reading routes, so the
		// window edge is no longer the boundary -- a card clamped to it would
		// slide underneath. Measuring the panel keeps this correct per route
		// and per breakpoint for free: /practice has no panel and falls back
		// to innerWidth, and the narrow rail reports its own left edge.
		const panelEl = document.querySelector('[data-study-panel]');
		const rightLimit = (panelEl?.getBoundingClientRect().left ?? window.innerWidth) - margin;

		if (cardLeft < margin) {
			shift = margin - cardLeft;
		} else if (cardRight > rightLimit) {
			shift = rightLimit - cardRight;
		} else {
			shift = 0;
		}
	});

	function show() {
		// A drag in progress or a resolved multi-word selection owns the
		// passage; the single-word gloss must stay out of the way.
		if (selection.dragging || selection.range) return;
		active = true;
		// A sustained gloss view is deliberate inspection; a passing pointer is not.
		inspectionTimer = setTimeout(() => { if (active) recordInspection(); }, 1200);
	}
	function hide() {
		active = false;
		clearTimeout(inspectionTimer);
	}

	$effect(() => {
		if (selection.dragging || selection.range) active = false;
	});

	const inSelection = $derived(
		selection.textId === textId && selection.contains(token.position)
	);

	// Mobile: the tapped token wears the ring the desktop :hover state gives.
	const inspected = $derived(
		mobile.active &&
			readerUi.inspectedToken?.textId === textId &&
			readerUi.inspectedToken?.position === token.position
	);

	// A route can replace a passage without navigating (practice advances cards
	// in place). Do not let the app-level sheet keep showing a token whose
	// owning occurrence no longer exists.
	onDestroy(() => {
		clearTimeout(inspectionTimer);
		if (readerUi.inspectedToken?.token === token) readerUi.clearInspect();
	});
</script>

<svelte:window onkeydown={handleWindowKeydown} />

<span
	bind:this={wrapperEl}
	id={domId}
	data-token-position={token.position}
	class="token"
	class:active
	class:inspected
	class:pooled={pooled || staged}
	class:fixed={!!stage && isSaved}
	class:under-drag={underDrag}
	class:in-selection={inSelection}
	style={`--underline-opacity: ${underlineOpacity}`}
	tabindex="0"
	role="button"
	aria-pressed={token.pos !== 'PUNCT' && !mobile.active ? isSaved || staged : undefined}
	aria-disabled={stage && isSaved && !mobile.active ? true : undefined}
	aria-label={token.pos !== 'PUNCT'
		? mobile.active
			? m.inspectWordLabel({ word: token.surface })
			: stage && !isSaved
				? staged
					? m.practiceVideoUnstageWord()
					: m.practiceVideoStageWord()
				: isSaved
					? m.unsaveWordLabel()
					: m.saveWordLabel()
		: undefined}
	aria-describedby={active && !mobile.active ? `gloss-${token.start}` : undefined}
	onmouseenter={show}
	onmouseleave={hide}
	onfocus={show}
	onblur={hide}
	onclick={activateToken}
	onkeydown={(e) => {
		if (e.key === 'Enter' || e.key === ' ') {
			e.preventDefault();
			activateToken(e);
		}
	}}
>
	{token.surface}{#if active && !mobile.active}
		<div
			bind:this={cardEl}
			id={`gloss-${token.start}`}
			class="card"
			role="tooltip"
			style={`--shift: ${shift}px`}
		>
			{#if token.pos !== 'PUNCT'}
				<div class="card-badges">
					{#if staged}
						<StrengthChip status="learning" label={m.practiceVideoAdding()} />
					{:else if isSaved}
						<StrengthChip status={status} />
					{/if}
					<svg
						class="save-icon"
						class:saved={isSaved || staged}
						class:pop={iconPop}
						viewBox="0 0 24 24"
						width="15"
						height="15"
						aria-hidden="true"
					>
						<path
							d="M6 2.5a1.5 1.5 0 0 0-1.5 1.5v17.5l7.5-5 7.5 5V4a1.5 1.5 0 0 0-1.5-1.5H6z"
							fill={isSaved || staged ? 'var(--sub-color)' : 'none'}
							stroke="var(--sub-color)"
							stroke-width="1.5"
							stroke-linejoin="round"
						/>
					</svg>
				</div>
			{/if}
			<WordCard
				lemma={token.lemma}
				translation={token.translation}
				altTranslations={token.altTranslations}
				frequencyRank={token.frequencyRank}
			>
				{#if glossParts.length > 0}
					<div class="gloss">
						{#each glossParts as part (part.category)}
							<MorphologyChip category={part.category} code={part.code} />
						{/each}
					</div>
				{/if}
			</WordCard>
		</div>
	{/if}
</span>{#if confirmOpen}
	<div class="confirm-backdrop">
		<div
			class="confirm-dialog"
			role="dialog"
			aria-modal="true"
			aria-labelledby={`unsave-title-${token.position}`}
		>
			<div class="confirm-heading">
				<span class="confirm-mark" aria-hidden="true">!</span>
				<div>
					<p class="confirm-eyebrow">{m.unsaveWordLabel()}</p>
					<h2 id={`unsave-title-${token.position}`}>{m.unsaveWordConfirmation()}</h2>
				</div>
			</div>
			<div class="confirm-actions">
				<button type="button" class="confirm-cancel" onclick={cancelUnsave}>{m.cancelButton()}</button>
				<button bind:this={confirmButtonEl} type="button" class="confirm-remove" onclick={confirmUnsave}>
					{m.removeButton()}
				</button>
			</div>
		</div>
	</div>
{/if}

<style>
	.token {
		position: relative;
		display: inline-block;
		border-radius: 2px;
		cursor: pointer;
		/* inline-block is a block container, so it re-applies the paragraph's
		   inherited text-indent (the mobile first-line seek-button indent) to
		   its own text -- prepending that gap to every token. Reset it here. */
		text-indent: 0;
		text-decoration: underline;
		/* Persistent marker: fades from full opacity at 'learning' to none
		   at 'known' (see --underline-opacity, set per-token from
		   wordLabels.ts's statusUnderlineOpacity) rather than switching off
		   at a single cutoff, so the mark itself reflects gradual progress.
		   color-mix keeps this on the existing --sub-color var instead of
		   adding new per-theme tier colors. */
		text-decoration-color: color-mix(
			in srgb,
			var(--sub-color) calc(var(--underline-opacity, 0) * 100%),
			transparent
		);
		text-decoration-thickness: 2px;
		text-underline-offset: 3px;
		transition: text-decoration-color 120ms ease;
	}

	/* Pool membership rides on a separate channel from the underline so both
	   are legible at once: a saved word staged for re-study keeps its mastery
	   underline and gains the pool tint. */
	.token.pooled {
		background: color-mix(in srgb, var(--tier-learning) 16%, transparent);
		box-shadow: 0 1px 0 color-mix(in srgb, var(--tier-learning) 60%, transparent);
	}

	/* Stage mode leaves saved words alone; unsaving stays in the reader. */
	.token.fixed {
		cursor: default;
	}

	/* The word being dragged gets a ring instead, so it reads as in motion. */
	.token.pooled.under-drag,
	.token.under-drag {
		box-shadow: 0 0 0 1px color-mix(in srgb, var(--tier-learning) 75%, transparent);
	}

	/* Multi-word selection tint. Background-only so it composes with the
	   mastery underline and the pool tint, the same discipline .pooled uses. */
	.token.in-selection {
		background: color-mix(in srgb, var(--main-color) 15%, transparent);
	}

	.token:hover,
	.token.active,
	.token.inspected,
	.token:focus-visible {
		text-decoration-color: var(--main-color);
	}

	/* Mobile: the tapped token gains a ring, replacing the desktop hover card
	   as the "this word is being looked at" signal. */
	.token.inspected {
		box-shadow: 0 0 0 2px var(--main-color);
	}

	.token:focus-visible {
		outline: 1px solid var(--main-color);
		outline-offset: 2px;
	}

	.card {
		position: absolute;
		left: calc(50% + var(--shift));
		top: calc(100% + 10px);
		transform: translateX(-50%);
		background: var(--sub-alt-color);
		border: 1px solid var(--sub-color);
		border-radius: 4px;
		padding: 0.6rem 0.75rem;
		width: 14rem;
		box-shadow: 0 8px 24px rgba(0, 0, 0, 0.35);
		z-index: 10;
		text-align: left;
		white-space: normal;
	}

	.card-badges {
		position: absolute;
		top: 0.5rem;
		right: 0.6rem;
		display: flex;
		align-items: center;
		gap: 0.35rem;
	}

	.save-icon {
		opacity: 0.6;
		transition:
			opacity 120ms ease,
			transform 120ms ease;
	}

	.save-icon.saved {
		opacity: 1;
	}

	.save-icon.pop {
		animation: save-icon-pop 220ms ease;
	}

	@keyframes save-icon-pop {
		0% {
			transform: scale(1);
		}
		45% {
			transform: scale(1.45);
		}
		100% {
			transform: scale(1);
		}
	}

	/* Reserve space so the absolutely-positioned badges row (WordCard has no
	   notion of it) never overlaps the first line of a long translation. */
	.card :global(.lemma) {
		padding-right: 3.5rem;
	}

	.gloss {
		margin: 0.35rem 0 0;
		display: flex;
		flex-wrap: wrap;
		gap: 0.3rem;
	}

	.confirm-backdrop {
		position: fixed;
		inset: 0;
		z-index: 100;
		display: grid;
		place-items: center;
		padding: 1rem;
		background: color-mix(in srgb, var(--bg-color) 78%, transparent);
	}

	.confirm-dialog {
		width: min(25rem, calc(100vw - 2rem));
		padding: 1.25rem;
		background: var(--sub-alt-color);
		border: 1px solid var(--sub-color);
		border-radius: 4px;
		box-shadow: 0 18px 48px rgba(0, 0, 0, 0.45);
	}

	.confirm-heading {
		display: flex;
		align-items: flex-start;
		gap: 0.75rem;
	}

	.confirm-mark {
		display: grid;
		flex: 0 0 1.6rem;
		place-items: center;
		width: 1.6rem;
		height: 1.6rem;
		border: 1px solid var(--sub-color);
		border-radius: 50%;
		color: var(--sub-color);
		font-family: var(--font-mono);
		font-size: 0.8rem;
		font-weight: 600;
	}

	.confirm-eyebrow {
		margin: 0 0 0.3rem;
		font-family: var(--font-mono);
		font-size: 0.65rem;
		letter-spacing: 0.1em;
		text-transform: uppercase;
		color: var(--sub-color);
	}

	.confirm-dialog h2 {
		margin: 0;
		font-family: var(--font-display);
		font-size: 1.25rem;
		font-weight: 500;
		line-height: 1.2;
		color: var(--text-color);
	}

	.confirm-actions {
		display: flex;
		justify-content: flex-end;
		gap: 0.5rem;
		margin-top: 1.25rem;
	}

	.confirm-actions button {
		font-family: var(--font-mono);
		font-size: 0.7rem;
		letter-spacing: 0.04em;
		border-radius: 4px;
		padding: 0.45rem 0.7rem;
		cursor: pointer;
	}

	.confirm-cancel {
		color: var(--text-color);
		background: var(--bg-color);
		border: 1px solid var(--sub-color);
	}

	.confirm-remove {
		color: var(--bg-color);
		background: var(--main-color);
		border: 1px solid var(--main-color);
	}

	.confirm-actions button:hover {
		border-color: var(--main-color);
	}

	.confirm-actions button:focus-visible {
		outline: 2px solid var(--main-color);
		outline-offset: 2px;
	}

</style>
