<script lang="ts">
	// The mobile home of HoverToken's gloss card: a card on the study sheet
	// rather than a floating popup, so it never covers the sentence. Shows the
	// single tapped word (readerUi.inspectedToken); when a phrase selection is
	// live it swaps to the phrase actions in the same slot -- the same
	// PHRASE_ACTIONS the desktop SelectionRibbon renders, and, for the actions
	// that show an inline result (listen / translate), the same SelectionCard.
	//
	// The inspection target carries its token and live saved-state map, so this
	// works in any route that renders HoverToken; the study registry remains an
	// optional source of whole-text occurrence counts and phrase-selection data.
	// Persistence is the shared saveWord.ts path.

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
		target && slot
			? (slot.tokens.find((candidate) => candidate.position === target.position) ?? target.token)
			: (target?.token ?? null)
	);
	const savedSenses = $derived(slot?.savedSenses ?? target?.savedSenses ?? null);

	const key = $derived(token ? vocabularyKey(token) : '');
	const status = $derived(savedSenses && key ? savedSenses[key] : undefined);
	const isSaved = $derived(status !== undefined);
	// Screens that stage words for a later save (practice's listen-first) turn
	// the bookmark into a stage/unstage toggle; saved words are left alone.
	const stage = $derived(target?.stage);
	const staged = $derived(!!stage && !!key && stage.isStaged(key));
	const occurrences = $derived(
		token && slot ? slot.tokens.filter((t) => vocabularyKey(t) === key).length : token ? 1 : 0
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

	// No unsave confirmation here, unlike HoverToken on desktop: the bookmark
	// is a deliberate, dedicated tap (not a click on the word itself), so a
	// modal would only add friction.
	function onBookmark() {
		if (!token || saving) return;
		if (stage) {
			if (!isSaved) stage.toggle(token);
			return;
		}
		void persist(isSaved);
	}
</script>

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
						{#if staged}
							<StrengthChip status="learning" label={m.practiceVideoAdding()} />
						{:else if isSaved && status}
							<StrengthChip {status} />
						{/if}
					</div>
				</WordCard>
			</div>
			<button
				type="button"
				class="save"
				aria-pressed={isSaved || staged}
				aria-label={stage && !isSaved
					? staged
						? m.practiceVideoUnstageWord()
						: m.practiceVideoStageWord()
					: isSaved
						? m.unsaveWordLabel()
						: m.saveWordLabel()}
				disabled={!!stage && isSaved}
				onclick={onBookmark}
			>
				<svg
					class="save-icon"
					class:saved={isSaved || staged}
					class:pop={iconPop}
					viewBox="0 0 24 24"
					width="17"
					height="17"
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
			</button>
		</div>
	</div>
{/if}

<style>
	.inspector {
		margin: 4px 12px 10px;
		padding: 11px 12px;
		border: 1px solid var(--sub-color);
		border-radius: var(--radius-sm);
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
		font-size: var(--text-label-sm);
		letter-spacing: var(--tracking-label);
		text-transform: uppercase;
		color: var(--sub-color);
	}

	.inspector :global(.lemma) {
		font-size: var(--text-title-sm);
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
		font-size: var(--text-label-sm);
		padding: 2px 7px;
		border-radius: var(--radius-pill);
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
		border-radius: var(--radius-sm);
		background: none;
		cursor: pointer;
	}

	.save:disabled {
		cursor: default;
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
		border-radius: var(--radius-sm);
		background: transparent;
		color: var(--text-color);
		font-family: var(--font-mono);
		font-size: var(--text-label-sm);
		letter-spacing: var(--tracking-label);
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
		border-radius: var(--radius-sm);
		background: none;
		color: var(--sub-color);
		font-family: var(--font-mono);
		font-size: var(--text-label-sm);
		letter-spacing: var(--tracking-label);
		text-transform: uppercase;
		cursor: pointer;
	}
</style>
