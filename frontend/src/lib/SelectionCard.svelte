<script lang="ts">
	import type { SentenceTranslation, Token } from '$lib/gen/text/v1/text_pb';
	import AudioContextPlayer from '$lib/AudioContextPlayer.svelte';
	import { m } from '$lib/paraglide/messages.js';
	import { selection, selectedTokens } from '$lib/selection.svelte';
	import { sentenceSegments, visibleChunks } from '$lib/selectionChunks';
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

	// Aligned view: one row per chunk the selection touches, with the full
	// sentence beneath and those chunks picked out. When no intersecting
	// sentence has an alignment (older texts, or the model's output failed
	// validation) this is empty and the card is the plain translation.
	const chunks = $derived(visibleChunks(translatedSentences, tokens, selection.range));

	// Publish the rows' token ranges so selected passage tokens can find their
	// row. Only while this is the translate card; cleared on teardown.
	$effect(() => {
		selection.setChunks(
			selection.action === 'translate'
				? chunks.map((c) => ({ lo: c.chunk.tokenStart, hi: c.chunk.tokenEnd }))
				: []
		);
		return () => selection.setChunks([]);
	});

	// Desktop links by hover. The mobile sheet has no hover, so a tap on a row
	// toggles the same state and the passage behind the sheet tints with it.
	function hoverChunk(index: number | null) {
		if (!inSheet) selection.hoveredChunk = index;
	}
	function tapChunk(index: number) {
		if (inSheet) selection.hoveredChunk = selection.hoveredChunk === index ? null : index;
	}
</script>

<div class="card" class:in-sheet={inSheet} role="group" aria-label={eyebrow}>
	<p class="eyebrow" class:tight={chunks.length > 0 && selection.action !== 'listen'}>{eyebrow}</p>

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
				{#if chunks.length > 0}
					<!-- Source cells are plain text, not TargetText: the card lives inside the
					     passage, and hover tokens here would collide with the passage's own
					     data-token-position lookups. Glosses are suppressed during a selection
					     anyway. Rows are reading support, so deliberately not focusable. -->
					<div class="rows">
						{#each chunks as c, i (i)}
							<!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_static_element_interactions -->
							<div
								class="row"
								class:linked={selection.hoveredChunk === i}
								onmouseenter={() => hoverChunk(i)}
								onmouseleave={() => hoverChunk(null)}
								onclick={() => tapChunk(i)}
							>
								<span class="src">{c.source}</span>
								<span class="arrow" aria-hidden="true">→</span>
								<span class="tgt">{c.target}</span>
							</div>
						{/each}
					</div>
					<div class="context">
						{#each translatedSentences as sentence (sentence.position)}
							<p class="full">
								{#each sentenceSegments(sentence, chunks) as seg, i (i)}
									{#if seg.chunk === null}{seg.text}{:else}<!-- svelte-ignore a11y_no_static_element_interactions --><span
											class="span"
											class:linked={selection.hoveredChunk === seg.chunk}
											onmouseenter={() => hoverChunk(seg.chunk)}
											onmouseleave={() => hoverChunk(null)}>{seg.text}</span
										>{/if}
								{/each}
							</p>
						{/each}
					</div>
				{:else}
					{#each translatedSentences as sentence (sentence.position)}
						<p class="translation">{sentence.translation}</p>
					{/each}
				{/if}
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

	/* The chunk rows carry their own 4px of vertical padding. */
	.eyebrow.tight {
		margin-bottom: 8px;
	}

	/* Translate */
	.translations {
		display: flex;
		max-height: 240px;
		flex-direction: column;
		gap: 10px;
		overflow-y: auto;
		overflow-x: hidden;
		/* The rows' hover tint bleeds out to the card padding. The bleed lives on
		   this scroller (negative margin cancelled by padding) rather than on the
		   rows: a negative margin on a child overflows the scroller sideways. */
		margin: 0 -6px;
		padding: 0 6px;
	}

	.rows {
		display: grid;
		/* The source column sizes to its longest chunk but stops at half the card,
		   so a long chunk wraps instead of crushing the translation column. */
		grid-template-columns: fit-content(50%) 14px minmax(0, 1fr);
		column-gap: 10px;
		/* Bleed into the scroller's padding so the row text lines up with the
		   eyebrow while the hover tint reaches the card padding. */
		margin: 0 -6px;
	}

	.row {
		grid-column: 1 / -1;
		display: grid;
		grid-template-columns: subgrid;
		align-items: baseline;
		padding: 4px 6px;
		border-radius: var(--radius-sm);
		background: transparent;
		transition: background 100ms ease;
	}

	.row.linked {
		background: color-mix(in srgb, var(--main-color) 32%, transparent);
	}

	.src {
		font-family: var(--font-body);
		font-size: var(--text-body-md);
		line-height: 1.4;
		color: var(--text-color);
	}

	.arrow {
		font-family: var(--font-mono);
		font-size: var(--text-label-md);
		color: var(--sub-color);
	}

	.tgt {
		font-family: var(--font-display);
		font-style: italic;
		font-size: var(--text-title-sm);
		line-height: 1.4;
		color: var(--text-color);
	}

	.context {
		display: flex;
		flex-direction: column;
		gap: 6px;
		padding-top: 10px;
		border-top: 1px solid color-mix(in srgb, var(--sub-color) 40%, transparent);
	}

	.full {
		margin: 0;
		font-family: var(--font-body);
		font-size: var(--text-body-md);
		line-height: 1.5;
		color: var(--sub-color);
	}

	.span {
		color: var(--text-color);
		border-radius: var(--radius-xs);
		transition: background 100ms ease;
	}

	.span.linked {
		background: color-mix(in srgb, var(--main-color) 32%, transparent);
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
