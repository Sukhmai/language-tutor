<script lang="ts">
	import type { SentenceTranslation, Token } from '$lib/gen/text/v1/text_pb';
	import AudioContextPlayer from '$lib/AudioContextPlayer.svelte';
	import { m } from '$lib/paraglide/messages.js';
	import { selection, selectedTokens } from '$lib/selection.svelte';
	import { vocabularyKey } from '$lib/textReport';

	let {
		textId,
		tokens,
		sentenceTranslations,
		savedSenses,
		inSheet = false
	}: {
		textId: string;
		tokens: Token[];
		sentenceTranslations: SentenceTranslation[];
		savedSenses: Record<string, string>;
		// Rendered inside the mobile study sheet's phrase inspector rather than
		// as a floating popover under the desktop ribbon: full-width, flat, and
		// padded to match the sheet's other cards.
		inSheet?: boolean;
	} = $props();

	const sel = $derived(selectedTokens(tokens, selection.range));
	const words = $derived(sel.filter((t) => t.pos !== 'PUNCT'));
	const newCount = $derived(
		words.filter((t) => savedSenses[vocabularyKey(t)] === undefined).length
	);

	const eyebrow = $derived(
		selection.action === 'listen' ? m.selectionCardListen() : m.selectionCardTranslation()
	);

	// --- Translate ----------------------------------------------------------
	// Selection translation is sentence-scoped: selecting any part of a
	// sentence shows the complete natural translation, and a selection crossing
	// boundaries shows every intersecting sentence in document order.
	const translatedSentences = $derived(
		selection.range
			? sentenceTranslations.filter(
					(sentence) =>
						sentence.tokenStart <= selection.range!.hi && sentence.tokenEnd >= selection.range!.lo
				)
			: []
	);

</script>

<div class="card" class:in-sheet={inSheet} role="group" aria-label={eyebrow}>
	<p class="eyebrow">{eyebrow}</p>

	{#if selection.action === 'listen'}
		{#if selection.range}
			<AudioContextPlayer
				{textId}
				tokenStart={selection.range.lo}
				tokenEnd={selection.range.hi}
			/>
		{/if}
	{:else}
		{#if translatedSentences.length > 0}
			<div class="translations">
				{#each translatedSentences as sentence (sentence.position)}
					<p class="translation">{sentence.translation}</p>
				{/each}
			</div>
		{:else}
			<p class="translation pending">{m.selectionTranslationPending()}</p>
		{/if}
		<p class="sub">{m.selectionWordSummary({ words: words.length, new: newCount })}</p>
	{/if}
</div>

<style>
	.card {
		width: 396px;
		margin-top: 6px;
		padding: 14px;
		background: var(--sub-alt-color);
		border: 1px solid var(--sub-color);
		border-radius: var(--radius-sm);
		box-shadow: var(--elev-popover);
		animation: sel-card-in 140ms ease;
	}

	.card.in-sheet {
		width: 100%;
		margin-top: 0;
		padding: 11px 12px;
		background: var(--bg-color);
		border-radius: var(--radius-sm);
		box-shadow: none;
	}

	.eyebrow {
		margin: 0 0 10px;
		font-family: var(--font-mono);
		font-size: var(--text-label-sm);
		letter-spacing: var(--tracking-label);
		text-transform: uppercase;
		color: var(--sub-color);
	}

	/* Translate */
	.translations {
		display: flex;
		max-height: 240px;
		flex-direction: column;
		gap: 10px;
		overflow-y: auto;
	}

	.translation {
		margin: 0;
		font-family: var(--font-display);
		font-style: italic;
		font-size: var(--text-title-sm);
		line-height: 1.4;
		color: var(--text-color);
	}

	.translation.pending {
		color: var(--sub-color);
	}

	.sub {
		margin: 10px 0 0;
		font-family: var(--font-mono);
		font-size: var(--text-label-sm);
		color: var(--sub-color);
	}

	@keyframes sel-card-in {
		from {
			opacity: 0;
			transform: translateY(4px);
		}
		to {
			opacity: 1;
			transform: none;
		}
	}
</style>
