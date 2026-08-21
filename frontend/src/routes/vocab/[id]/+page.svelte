<script lang="ts">
	import { getLocale } from '$lib/paraglide/runtime.js';
	import { m } from '$lib/paraglide/messages.js';
	import { defaultInputLanguage } from '$lib/languages';
	import { posLabel, statusColorVar } from '$lib/wordLabels';
	import WordCard from '$lib/WordCard.svelte';
	import type { WordContextRef } from '$lib/gen/vocab/v1/vocab_pb';
	import type { PageData } from './$types';

	let { data }: { data: PageData } = $props();

	const detail = $derived(data.detail);
	const word = $derived(detail.word);
	const contexts = $derived(detail.contexts);

	const INITIAL_CONTEXTS = 3;
	let showAll = $state(false);
	// Collapse back to three whenever a different word is opened, or the
	// expansion would leak across navigations.
	$effect(() => {
		word?.lemma;
		showAll = false;
	});

	const visibleContexts = $derived(showAll ? contexts : contexts.slice(0, INITIAL_CONTEXTS));
	const hiddenCount = $derived(Math.max(contexts.length - INITIAL_CONTEXTS, 0));

	const dateFormatter = new Intl.DateTimeFormat(getLocale(), { dateStyle: 'medium' });

	/** Splits a context sentence around its occurrence.
	 *
	 *  occurrenceStart/End are RUNE offsets (they come from Go, which indexes
	 *  []rune), so the sentence has to be split on its code points. Using
	 *  String.prototype.slice would drift on any astral character and mark the
	 *  wrong span. */
	function splitContext(context: WordContextRef): [string, string, string] {
		const runes = Array.from(context.sentence);
		const start = Math.max(0, Math.min(context.occurrenceStart, runes.length));
		const end = Math.max(start, Math.min(context.occurrenceEnd, runes.length));
		return [
			runes.slice(0, start).join(''),
			runes.slice(start, end).join(''),
			runes.slice(end).join('')
		];
	}
</script>

<main style={`--tier-color: var(${statusColorVar(word?.status)})`}>
	<p class="eyebrow">
		{m.vocabWordEyebrow({ lang: (word?.language ?? defaultInputLanguage).toUpperCase() })}
	</p>

	<div class="identity">
		<h1>{word?.lemma}</h1>
		{#if word?.pos}
			<span class="pos">{posLabel(word.pos)}</span>
		{/if}
		{#if word && word.frequencyRank > 0}
			<span class="rank">#{word.frequencyRank.toLocaleString(getLocale())}</span>
		{/if}
	</div>

	{#if word}
		<div class="senses">
			<WordCard
				lemma={word.lemma}
				translation={word.translation}
				altTranslations={word.altTranslations}
				frequencyRank={0}
			/>
		</div>
	{/if}

	<hr />

	<p class="eyebrow">{m.vocabSeenInLabel({ count: detail.contextCount })}</p>

	{#if contexts.length === 0}
		<p class="quiet">{m.vocabNoContexts()}</p>
	{:else}
		<div class="contexts">
			{#each visibleContexts as context (context.id)}
				{@const [before, occurrence, after] = splitContext(context)}
				<div class="context">
					<p class="sentence">{before}<span class="mark">{occurrence}</span>{after}</p>
					<div class="meta">
						<span>{dateFormatter.format(new Date(context.seenAt))}</span>
						<span class="sep" aria-hidden="true">·</span>
						<span class="source">{context.textTitle}</span>
						<a href={`/thread/${context.threadId}#token-${context.tokenPosition}`}>
							{m.vocabOpenInText()}
						</a>
					</div>
				</div>
			{/each}
		</div>

		{#if hiddenCount > 0 && !showAll}
			<button type="button" class="more" onclick={() => (showAll = true)}>
				{m.vocabShowMoreContexts({ count: hiddenCount })}
			</button>
		{/if}
	{/if}
</main>

<style>
	/* The reading column's measure and rhythm, deliberately: these are
	   sentences, so they get the passage's treatment rather than a metadata
	   table's. */
	main {
		flex: 1 1 auto;
		min-width: 0;
		max-width: 30rem;
		margin: 0 auto;
		padding: 3rem 1.5rem;
	}

	.eyebrow {
		margin: 0 0 0.75rem;
		font-family: var(--font-mono);
		font-size: 0.6875rem;
		letter-spacing: 0.12em;
		text-transform: uppercase;
		color: var(--sub-color);
	}

	.identity {
		display: flex;
		align-items: baseline;
		gap: 0.75rem;
	}

	h1 {
		margin: 0;
		font-family: var(--font-display);
		font-style: italic;
		font-size: 2.125rem;
		font-weight: 400;
		line-height: 1.1;
		color: var(--text-color);
	}

	.rank {
		font-family: var(--font-mono);
		font-size: 0.625rem;
		color: color-mix(in srgb, var(--sub-color) 70%, var(--bg-color));
	}

	.pos {
		padding: 0.18rem 0.38rem;
		border: 1px solid color-mix(in srgb, var(--sub-color) 45%, transparent);
		border-radius: 999px;
		color: var(--sub-color);
		font-family: var(--font-mono);
		font-size: 0.5625rem;
		letter-spacing: 0.08em;
		text-transform: uppercase;
	}

	.senses {
		margin-top: 0.5rem;
	}

	hr {
		margin: 1.75rem 0 1.5rem;
		border: none;
		border-top: 1px solid var(--sub-color);
		opacity: 0.35;
	}

	.contexts {
		display: flex;
		flex-direction: column;
		gap: 1.25rem;
	}

	.context {
		display: flex;
		flex-direction: column;
		gap: 0.375rem;
	}

	.sentence {
		margin: 0;
		font-family: var(--font-body);
		font-size: 1rem;
		line-height: 1.85;
		color: color-mix(in srgb, var(--text-color) 75%, var(--bg-color));
	}

	.mark {
		border-bottom: 1px solid var(--tier-color);
		color: var(--text-color);
	}

	.meta {
		display: flex;
		align-items: center;
		gap: 0.5rem;
		font-family: var(--font-mono);
		font-size: 0.5625rem;
		letter-spacing: 0.04em;
		text-transform: uppercase;
		color: color-mix(in srgb, var(--sub-color) 55%, var(--bg-color));
	}

	.meta .sep {
		color: color-mix(in srgb, var(--sub-color) 35%, var(--bg-color));
	}

	.meta .source {
		overflow: hidden;
		flex: 0 1 auto;
		color: color-mix(in srgb, var(--sub-color) 75%, var(--bg-color));
		text-overflow: ellipsis;
		white-space: nowrap;
	}

	.meta a {
		flex: 0 0 auto;
		color: var(--main-color);
		text-decoration: none;
	}

	.meta a:hover {
		text-decoration: underline;
	}

	.more {
		margin-top: 1.25rem;
		padding: 0;
		border: none;
		background: none;
		color: var(--main-color);
		font-family: var(--font-mono);
		font-size: 0.5625rem;
		letter-spacing: 0.08em;
		text-transform: uppercase;
		cursor: pointer;
	}

	.quiet {
		margin: 0;
		font-family: var(--font-display);
		font-style: italic;
		color: var(--sub-color);
	}
</style>
