<script lang="ts">
	import type { Token } from '$lib/gen/text/v1/text_pb';
	import HoverToken from '$lib/HoverToken.svelte';
	import { m } from '$lib/paraglide/messages.js';
	import type { alignLine, LineWordStatus } from './grading';
	import { summarize } from './dictationLogic';

	// The answered dictation line: a summary row, then the correct transcript
	// with each word marked by how the learner did, hoverable for its meaning
	// and clickable to replay just that word.
	let {
		diff,
		passed,
		textId,
		tokens,
		savedSenses,
		playable,
		activeIndex = -1,
		onword
	}: {
		diff: ReturnType<typeof alignLine>;
		passed: boolean;
		textId: string;
		/** The token behind each transcript word, or null when it couldn't be matched. */
		tokens: (Token | null)[];
		savedSenses: Record<string, string>;
		/** Whether each word has audio timing, i.e. can be replayed. */
		playable: boolean[];
		/** The word being spoken right now, or -1. */
		activeIndex?: number;
		onword: (index: number) => void;
	} = $props();

	const summary = $derived(summarize(diff.words, diff.extras, passed));

	type Item = { index: number; text: string; before: string; after: string };
	const items = $derived.by(() => {
		const out: Item[] = [];
		let before = '';
		for (const segment of diff.correct.segments) {
			if (segment.word === null) {
				const punctuation = segment.text.trim();
				if (out.length === 0) before += punctuation;
				else out[out.length - 1].after += punctuation;
			} else {
				out.push({ index: segment.word, text: segment.text, before, after: '' });
				before = '';
			}
		}
		return out;
	});

	const TONE: Record<LineWordStatus, string> = {
		hit: 'var(--text-color)',
		near: 'var(--label-tense)',
		wrong: 'var(--error-color)',
		miss: 'var(--error-color)'
	};

	function markStyle(status: LineWordStatus): string {
		if (status === 'near') return 'text-decoration-style: dotted; text-decoration-color: var(--label-tense);';
		if (status === 'hit') return '';
		return 'text-decoration-style: solid; text-decoration-color: color-mix(in srgb, var(--error-color) 60%, transparent);';
	}

	function verdictLabel(status: LineWordStatus): string {
		if (status === 'near') return m.dictationVerdictAccent();
		if (status === 'wrong') return m.dictationVerdictWrong();
		return m.dictationVerdictMissed();
	}
</script>

<div class="summary">
	<span class="pill" class:missed={summary.pill === 'missed'} class:accents={summary.pill === 'accents'}>
		{#if summary.pill === 'missed'}
			{m.practiceMissedPill()}
		{:else if summary.pill === 'accents'}
			{m.dictationCorrectAccents()}
		{:else}
			✓ {m.practiceCorrectPillFirst()}
		{/if}
	</span>
	<span class="heard">{m.dictationHeard({ n: summary.heard, total: summary.total })}</span>
	<span class="counts">
		{#if summary.accent > 0}
			<span class="count"><i style="background: var(--label-tense)"></i>{summary.accent === 1 ? m.dictationAccentOne({ n: 1 }) : m.dictationAccentOther({ n: summary.accent })}</span>
		{/if}
		{#if summary.missed > 0}
			<span class="count"><i style="background: var(--error-color)"></i>{m.dictationMissed({ n: summary.missed })}</span>
		{/if}
		{#if summary.wrong > 0}
			<span class="count"><i style="background: var(--error-color)"></i>{summary.wrong === 1 ? m.dictationWrongOne({ n: 1 }) : m.dictationWrongOther({ n: summary.wrong })}</span>
		{/if}
		{#if summary.extra > 0}
			<span class="count"><i style="background: var(--error-color)"></i>{m.dictationExtra({ n: summary.extra })}</span>
		{/if}
	</span>
</div>

<p class="transcript">
	{#each items as item (item.index)}
		{@const result = diff.words[item.index]}
		{@const token = tokens[item.index]}
		<span class="slot">
			<span class="word" class:playing={activeIndex === item.index} style="color: {TONE[result.status]}">
				{item.before}{#if token}<HoverToken
						{token}
						{textId}
						{savedSenses}
						anchorId={`dictation-word-${item.index}`}
						plainMark
						markStyle={markStyle(result.status)}
						footer={playable[item.index] ? m.dictationClickHear() : ''}
						onactivate={() => playable[item.index] && onword(item.index)}
					>{#snippet verdict()}{#if result.status !== 'hit'}<span class="verdict-label" style="color: {TONE[result.status]}">{verdictLabel(result.status)}</span>
							{#if result.status === 'miss'}{m.dictationNotWritten()}{:else}{m.dictationYouWrote({ typed: result.typed ?? '', word: item.text })}{/if}{/if}{/snippet}</HoverToken
					>{:else}<button type="button" class="plain" disabled={!playable[item.index]} onclick={() => onword(item.index)}>{item.text}</button>{/if}{item.after}
			</span>
			<span class="label" class:struck={result.status === 'wrong'} style="color: {TONE[result.status === 'near' ? 'near' : 'miss']}">
				{#if result.status === 'near' || result.status === 'wrong'}{result.typed}{:else if result.status === 'miss'}{m.dictationMissedLabel()}{/if}
			</span>
		</span>
	{/each}
	{#each diff.extras as extra, i (i)}
		<span class="slot">
			<span class="word"></span>
			<span class="label struck" style="color: var(--error-color)">+{extra}</span>
		</span>
	{/each}
</p>

<style>
	.summary { display: flex; align-items: center; flex-wrap: wrap; gap: 10px; }
	.pill {
		padding: 3px 10px; border-radius: var(--radius-pill); font-family: var(--font-mono);  font-size: var(--text-label-md);  font-weight: 400; text-transform: uppercase; letter-spacing: var(--tracking-label);
		color: var(--success-color); background: color-mix(in srgb, var(--success-color) 14%, transparent);
		border: 1px solid color-mix(in srgb, var(--success-color) 45%, transparent);
	}
	.pill.accents { color: var(--label-tense); background: color-mix(in srgb, var(--label-tense) 14%, transparent); border-color: color-mix(in srgb, var(--label-tense) 45%, transparent); }
	.pill.missed { color: var(--error-color); background: color-mix(in srgb, var(--error-color) 14%, transparent); border-color: color-mix(in srgb, var(--error-color) 45%, transparent); }
	.heard { font-family: var(--font-mono);  font-size: var(--text-label-md);  font-weight: 400; color: var(--text-color); }
	.counts { margin-left: auto; display: flex; flex-wrap: wrap; gap: 12px; font-family: var(--font-mono);  font-size: var(--text-label-md);  font-weight: 400; color: var(--text-color); }
	.count { display: inline-flex; align-items: center; gap: 5px; }
	.count i { width: 8px; height: 8px; display: inline-block; }

	.transcript { margin: 0; display: flex; flex-wrap: wrap; justify-content: center; column-gap: 0.22em; row-gap: 6px; font-family: var(--font-body); font-size: var(--text-title-md); line-height: 1.45; }
	.slot { display: inline-flex; flex-direction: column; align-items: center; }
	.word { padding: 0 2px; border-radius: var(--radius-xs); min-height: 1.45em; }
	.word:hover { background: color-mix(in srgb, var(--main-color) 9%, transparent); }
	.word.playing { background: color-mix(in srgb, var(--main-color) 16%, transparent); }
	.word :global(.token) { text-decoration-thickness: 2px; text-underline-offset: 5px; }
	.plain { padding: 0; border: 0; background: none; color: inherit; font: inherit; cursor: pointer; }
	.plain:disabled { cursor: default; }
	.label { height: 17px; font-family: var(--font-mono);  font-size: var(--text-label-md);  font-weight: 400; line-height: 17px; white-space: nowrap; }
	.label.struck { text-decoration: line-through; }
	.verdict-label { display: block; margin-bottom: 2px; font-family: var(--font-mono);  font-size: var(--text-label-sm);  font-weight: 400; text-transform: uppercase; letter-spacing: var(--tracking-label); }
</style>
