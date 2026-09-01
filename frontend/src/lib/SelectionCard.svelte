<script lang="ts">
	import type { Token } from '$lib/gen/text/v1/text_pb';
	import AudioContextPlayer from '$lib/AudioContextPlayer.svelte';
	import { m } from '$lib/paraglide/messages.js';
	import { selection, selectedTokens } from '$lib/selection.svelte';
	import { vocabularyKey } from '$lib/textReport';
	import { posLabel, tenseLabel, moodLabel, personLabel, numberLabel } from '$lib/wordLabels';

	let {
		textId,
		content,
		tokens,
		savedSenses
	}: {
		textId: string;
		content: string;
		tokens: Token[];
		savedSenses: Record<string, string>;
	} = $props();

	const sel = $derived(selectedTokens(tokens, selection.range));
	const words = $derived(sel.filter((t) => t.pos !== 'PUNCT'));
	const analyzed = $derived(words.filter((t) => t.pos || t.tense || t.number));
	const newCount = $derived(
		words.filter((t) => savedSenses[vocabularyKey(t)] === undefined).length
	);

	const eyebrow = $derived(
		selection.action === 'listen'
			? m.selectionCardListen()
			: selection.action === 'translate'
				? m.selectionCardTranslation()
				: m.selectionCardGrammar()
	);

	// --- Grammar -------------------------------------------------------------
	const grammarRows = $derived(
		analyzed.slice(0, 4).map((t) => ({
			surface: t.surface,
			labels: [
				posLabel(t.pos),
				tenseLabel(t.tense),
				moodLabel(t.mood),
				personLabel(t.person),
				numberLabel(t.number)
			]
				.filter(Boolean)
				.join(' · ')
		}))
	);
	const grammarMore = $derived(Math.max(0, analyzed.length - 4));

	// --- Translate (mock: stitched per-token glosses) ----------------------
	const roughGloss = $derived(
		words
			.map((t) => t.translation)
			.filter(Boolean)
			.join(' ')
	);

</script>

<div class="card" role="group" aria-label={eyebrow}>
	<p class="eyebrow">{eyebrow}</p>

	{#if selection.action === 'listen'}
		{#if selection.range}
			<AudioContextPlayer
				{textId}
				tokenStart={selection.range.lo}
				tokenEnd={selection.range.hi}
			/>
		{/if}
	{:else if selection.action === 'translate'}
		<p class="translation">{roughGloss || m.selectionTranslationPending()}</p>
		<p class="sub">{m.selectionWordSummary({ words: words.length, new: newCount })}</p>
	{:else}
		<div class="grammar">
			{#each grammarRows as row (row.surface)}
				<div class="grow">
					<span class="surface">{row.surface}</span>
					<span class="labels">{row.labels}</span>
				</div>
			{/each}
			{#if grammarMore > 0}
				<p class="sub">{m.selectionGrammarMore({ count: grammarMore })}</p>
			{/if}
		</div>
	{/if}
</div>

<style>
	.card {
		width: 396px;
		margin-top: 6px;
		padding: 14px;
		background: var(--sub-alt-color);
		border: 1px solid var(--sub-color);
		border-radius: 5px;
		box-shadow: 0 12px 32px color-mix(in srgb, var(--text-color) 22%, transparent);
		animation: sel-card-in 140ms ease;
	}

	.eyebrow {
		margin: 0 0 10px;
		font-family: var(--font-mono);
		font-size: 9.5px;
		letter-spacing: 0.12em;
		text-transform: uppercase;
		color: var(--sub-color);
	}

	/* Translate */
	.translation {
		margin: 0;
		font-family: var(--font-display);
		font-style: italic;
		font-size: 17px;
		line-height: 1.4;
		color: var(--text-color);
	}

	.sub {
		margin: 10px 0 0;
		font-family: var(--font-mono);
		font-size: 10px;
		letter-spacing: 0.04em;
		color: var(--sub-color);
	}

	/* Grammar */
	.grammar {
		display: flex;
		flex-direction: column;
		gap: 9px;
	}

	.grow {
		display: flex;
		align-items: baseline;
		justify-content: space-between;
		gap: 10px;
	}

	.surface {
		font-family: var(--font-display);
		font-style: italic;
		font-size: 15px;
		color: var(--text-color);
	}

	.labels {
		font-family: var(--font-mono);
		font-size: 10px;
		letter-spacing: 0.03em;
		color: var(--label-mood);
		text-align: right;
	}

	.grammar .sub {
		margin: 0;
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
