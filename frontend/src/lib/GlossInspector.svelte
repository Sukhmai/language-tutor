<script lang="ts">
	// The mobile home of HoverToken's gloss card: a card on the study sheet
	// rather than a floating popup, so it never covers the sentence. Shows the
	// single tapped word (readerUi.inspectedToken); when a phrase selection is
	// live it swaps to the phrase actions in the same slot -- the same
	// PHRASE_ACTIONS the desktop SelectionRibbon renders, and, for the actions
	// that show an inline result (listen / translate), the same SelectionCard.
	//
	// Composition is duplicated from HoverToken's .card rather than shared, to
	// keep HoverToken (and /practice, which renders it) untouched. Persistence
	// is the shared saveWord.ts path.

	import type { MorphologyCategory } from '$lib/MorphologyChip.svelte';
	import MorphologyChip from '$lib/MorphologyChip.svelte';
	import StrengthChip from '$lib/StrengthChip.svelte';
	import WordCard from '$lib/WordCard.svelte';
	import SelectionActionIcon from '$lib/SelectionActionIcon.svelte';
	import SelectionCard from '$lib/SelectionCard.svelte';
	import { m } from '$lib/paraglide/messages.js';
	import { readerUi } from '$lib/readerUi.svelte';
	import { actionHasCard, PHRASE_ACTIONS, selection } from '$lib/selection.svelte';
	import { studyReport } from '$lib/studyReport.svelte';
	import { toggleSavedWord } from '$lib/saveWord';
	import { vocabularyKey } from '$lib/textReport';

	const phraseMode = $derived(selection.range !== null);

	// Phrase mode is scoped to selection.textId, not readerUi.inspectedToken
	// (which is null while a range is live), so it needs its own slot lookup.
	const phraseSlot = $derived(
		selection.range
			? (studyReport.slots.find((s) => s.textId === selection.textId) ?? null)
			: null
	);

	const target = $derived(readerUi.inspectedToken);

	const slot = $derived(
		target ? (studyReport.slots.find((s) => s.textId === target.textId) ?? null) : null
	);
	const token = $derived(
		target && slot ? (slot.tokens.find((t) => t.position === target.position) ?? null) : null
	);
	const savedSenses = $derived(slot?.savedSenses ?? null);

	const key = $derived(token ? vocabularyKey(token) : '');
	const status = $derived(savedSenses && key ? savedSenses[key] : undefined);
	const isSaved = $derived(status !== undefined);
	const occurrences = $derived(
		token && slot ? slot.tokens.filter((t) => vocabularyKey(t) === key).length : 0
	);

	type GlossPart = { category: MorphologyCategory; code: string };
	const glossParts = $derived<GlossPart[]>(
		token
			? (
					[
						['pos', token.pos],
						['tense', token.tense],
						['mood', token.mood],
						['person', token.person],
						['number', token.number]
					] as const
				)
					.filter(([, code]) => code !== '')
					.map(([category, code]) => ({ category, code }))
			: []
	);

	let saving = $state(false);
	let iconPop = $state(false);
	let confirmOpen = $state(false);
	let confirmButtonEl: HTMLButtonElement | undefined = $state();

	async function persist(wasSaved: boolean) {
		if (!token || !savedSenses || !target || saving) return;
		saving = true;
		await toggleSavedWord({
			textId: target.textId,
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

	function onBookmark() {
		if (!token || saving) return;
		if (isSaved) {
			confirmOpen = true;
			return;
		}
		void persist(false);
	}

	function cancelUnsave() {
		confirmOpen = false;
	}
	async function confirmUnsave() {
		if (!confirmOpen || saving) return;
		confirmOpen = false;
		await persist(true);
	}

	function onWindowKeydown(event: KeyboardEvent) {
		if (confirmOpen && event.key === 'Escape') {
			event.preventDefault();
			cancelUnsave();
		}
	}

	$effect(() => {
		if (confirmOpen) confirmButtonEl?.focus();
	});
</script>

<svelte:window onkeydown={onWindowKeydown} />

{#if phraseMode}
	<div class="inspector phrase" role="group" aria-label={m.selectionRibbonLabel()}>
		<div class="phrase-row">
			<div class="phrase-actions">
				{#each PHRASE_ACTIONS as b (b.id)}
					<button
						type="button"
						class="phrase-act"
						class:active={selection.action === b.id}
						aria-pressed={selection.action === b.id}
						onclick={() => selection.pick(b.id)}
					>
						<SelectionActionIcon name={b.id} />
						<span>{b.label()}</span>
					</button>
				{/each}
			</div>
			<button type="button" class="phrase-dismiss" onclick={() => selection.clear()}>
				{m.selectionDismiss()}
			</button>
		</div>
		{#if phraseSlot && actionHasCard(selection.action)}
			<SelectionCard
				inSheet
				textId={phraseSlot.textId}
				tokens={phraseSlot.tokens}
				sentenceTranslations={phraseSlot.sentenceTranslations}
				savedSenses={phraseSlot.savedSenses}
			/>
		{/if}
	</div>
{:else if token}
	<div class="inspector">
		<div class="top">
			<div class="text-col">
				<p class="eyebrow">
					{token.lemma} · {m.glossOccurrences({ count: occurrences })}
				</p>
				<WordCard
					lemma={token.lemma}
					translation={token.translation}
					altTranslations={token.altTranslations}
					frequencyRank={0}
				>
					<div class="chips">
						{#each glossParts as part (part.category)}
							<MorphologyChip category={part.category} code={part.code} />
						{/each}
						{#if token.frequencyRank > 0}
							<span class="freq-chip">#{token.frequencyRank}</span>
						{/if}
						{#if isSaved && status}
							<StrengthChip {status} />
						{/if}
					</div>
				</WordCard>
			</div>
			<button
				type="button"
				class="save"
				aria-pressed={isSaved}
				aria-label={isSaved ? m.unsaveWordLabel() : m.saveWordLabel()}
				onclick={onBookmark}
			>
				<svg
					class="save-icon"
					class:saved={isSaved}
					class:pop={iconPop}
					viewBox="0 0 24 24"
					width="17"
					height="17"
					aria-hidden="true"
				>
					<path
						d="M6 2.5a1.5 1.5 0 0 0-1.5 1.5v17.5l7.5-5 7.5 5V4a1.5 1.5 0 0 0-1.5-1.5H6z"
						fill={isSaved ? 'var(--sub-color)' : 'none'}
						stroke="var(--sub-color)"
						stroke-width="1.5"
						stroke-linejoin="round"
					/>
				</svg>
			</button>
		</div>
	</div>
{/if}

{#if confirmOpen}
	<div class="confirm-backdrop">
		<div class="confirm-dialog" role="dialog" aria-modal="true" aria-labelledby="gloss-unsave-title">
			<div class="confirm-heading">
				<span class="confirm-mark" aria-hidden="true">!</span>
				<div>
					<p class="confirm-eyebrow">{m.unsaveWordLabel()}</p>
					<h2 id="gloss-unsave-title">{m.unsaveWordConfirmation()}</h2>
				</div>
			</div>
			<div class="confirm-actions">
				<button type="button" class="confirm-cancel" onclick={cancelUnsave}>{m.cancelButton()}</button>
				<button
					bind:this={confirmButtonEl}
					type="button"
					class="confirm-remove"
					onclick={confirmUnsave}
				>
					{m.removeButton()}
				</button>
			</div>
		</div>
	</div>
{/if}

<style>
	.inspector {
		margin: 4px 12px 10px;
		padding: 11px 12px;
		border: 1px solid var(--sub-color);
		border-radius: 6px;
		background: var(--bg-color);
	}

	.top {
		display: flex;
		align-items: flex-start;
		justify-content: space-between;
		gap: 10px;
	}

	.text-col {
		min-width: 0;
	}

	.eyebrow {
		margin: 0 0 2px;
		font-family: var(--font-mono);
		font-size: 9px;
		letter-spacing: 0.12em;
		text-transform: uppercase;
		color: var(--sub-color);
	}

	.inspector :global(.lemma) {
		font-size: 19px;
		line-height: 1.15;
	}

	.chips {
		display: flex;
		flex-wrap: wrap;
		gap: 5px;
		margin-top: 8px;
	}

	.freq-chip {
		font-family: var(--font-mono);
		font-size: 10px;
		padding: 2px 7px;
		border-radius: 999px;
		color: var(--sub-color);
		border: 1px solid color-mix(in srgb, var(--sub-color) 45%, transparent);
	}

	.save {
		display: grid;
		place-items: center;
		width: 44px;
		height: 44px;
		flex: 0 0 auto;
		border: 1px solid var(--sub-color);
		border-radius: 6px;
		background: none;
		cursor: pointer;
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

	/* --- phrase actions ------------------------------------------------- */
	.inspector.phrase {
		display: flex;
		flex-direction: column;
		gap: 8px;
	}

	.phrase-row {
		display: flex;
		align-items: center;
		gap: 8px;
	}

	.phrase-actions {
		display: flex;
		flex: 1 1 auto;
		gap: 4px;
	}

	.phrase-act {
		display: flex;
		flex: 1 1 0;
		flex-direction: column;
		align-items: center;
		gap: 3px;
		min-height: 44px;
		justify-content: center;
		padding: 4px 2px;
		border: none;
		border-radius: 4px;
		background: transparent;
		color: var(--text-color);
		font-family: var(--font-mono);
		font-size: 8.5px;
		letter-spacing: 0.06em;
		text-transform: uppercase;
		cursor: pointer;
	}

	.phrase-act.active {
		background: var(--main-color);
		color: var(--bg-color);
	}

	.phrase-dismiss {
		flex: 0 0 auto;
		min-height: 44px;
		padding: 0 10px;
		border: 1px solid var(--sub-color);
		border-radius: 4px;
		background: none;
		color: var(--sub-color);
		font-family: var(--font-mono);
		font-size: 9px;
		letter-spacing: 0.06em;
		text-transform: uppercase;
		cursor: pointer;
	}

	/* --- confirm dialog (mirrors HoverToken) --------------------------- */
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
</style>
