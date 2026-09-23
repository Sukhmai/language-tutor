<script lang="ts">
	import { untrack } from 'svelte';
	import { goto } from '$app/navigation';
	import { deserialize } from '$app/forms';
	import { getLocale } from '$lib/paraglide/runtime.js';
	import { m } from '$lib/paraglide/messages.js';
	import RunTiles, { type TriviaOutcome } from '$lib/practice/RunTiles.svelte';
	import PotentialStrip from '$lib/practice/PotentialStrip.svelte';
	import ClueReached from '$lib/practice/ClueReached.svelte';
	import type { TriviaResolution, TriviaRunDetail } from '$lib/gen/trivia/v1/trivia_pb';
	import type { PageData } from './$types';

	let { data }: { data: PageData } = $props();

	// A local $state copy (not the raw `data` prop) so saving a word can mutate
	// `item.saved` in place and have the UI pick it up, matching the runner's
	// pattern for `resolution.saved`.
	let recap = $state<TriviaRunDetail | undefined>(untrack(() => data.recap));
	$effect(() => {
		recap = data.recap;
	});
	let savingId = $state('');

	async function saveWord(item: TriviaResolution) {
		if (item.saved || savingId === item.itemId || !recap) return;
		savingId = item.itemId;
		try {
			const form = new FormData();
			form.set('runId', recap.runId);
			form.set('itemId', item.itemId);
			const response = await fetch('?/save', { method: 'POST', body: form });
			const result = deserialize(await response.text());
			if (result.type === 'success') item.saved = true;
		} finally {
			savingId = '';
		}
	}
	const history = $derived((recap?.history ?? []) as TriviaOutcome[]);
	const items = $derived(recap?.items ?? []);
	const delta = $derived((recap?.solvedCount ?? 0) - (recap?.previousSolvedCount ?? 0));

	const timeFmt = $derived(
		new Intl.DateTimeFormat(getLocale(), { hour: '2-digit', minute: '2-digit' })
	);
	const completedLabel = $derived(recap?.completedAt ? timeFmt.format(new Date(recap.completedAt)) : '');

	const MATCH_GLYPH: Record<string, string> = { exact: '=', fuzzy: '≈', translation: '⇄' };

	function mark(result: string): string {
		if (result === 'correct') return '✓';
		if (result === 'no_buzz') return '–';
		return '✕';
	}
	function markColor(result: string): string {
		if (result === 'correct') return 'var(--label-number)';
		if (result === 'no_buzz') return 'var(--sub-color)';
		return 'var(--error-color)';
	}
	function answerColor(result: string): string {
		if (result === 'correct') return 'var(--label-number)';
		if (result === 'no_buzz') return 'color-mix(in srgb, var(--sub-color) 80%, var(--bg-color))';
		return 'var(--error-color)';
	}
	function clueColor(result: string): string {
		return result === 'correct' ? 'var(--main-color)' : 'var(--error-color)';
	}
	function clueSentenceIndex(item: TriviaResolution): number {
		return item.result === 'no_buzz' ? 0 : item.sentenceIndex;
	}

	function startNewRun() {
		goto('/practice/trivia');
	}

	function onWindowKeydown(event: KeyboardEvent) {
		const target = event.target as HTMLElement | null;
		const typing = target !== null && (target.tagName === 'INPUT' || target.tagName === 'TEXTAREA');
		if (typing || event.key !== 'Enter') return;
		event.preventDefault();
		startNewRun();
	}
</script>

<svelte:window onkeydown={onWindowKeydown} />

<main class="recap">
	{#if recap}
		<div class="head">
			<span class="eyebrow"><i class="diamond" aria-hidden="true"></i>{completedLabel}</span>
			<span class="score">
				<span class="count">{recap.solvedCount}</span>
				<span
					class="best"
					class:new-best={recap.newPersonalBest}
					aria-label={recap.newPersonalBest
						? m.triviaNewPersonalBest()
						: m.triviaPersonalBest({ best: recap.personalBest })}
					>▲{recap.personalBest}{recap.newPersonalBest ? '✓' : ''}</span
				>
				{#if delta > 0}
					<span class="delta" aria-label={m.triviaRecapDelta({ delta: `+${delta}` })}>+{delta}</span>
				{/if}
			</span>
		</div>

		<div class="chain">
			<div class="chain-side">
				<i class="diamond" aria-hidden="true"></i>
				<RunTiles {history} height="10px" gap="3px" />
			</div>
			<span class="arrow" aria-hidden="true">→</span>
			<button type="button" class="chain-next" onclick={startNewRun}>
				<span class="chain-next-top">
					<span class="chain-next-left"><i class="diamond" aria-hidden="true"></i>▲{recap.personalBest}</span>
					<span class="chain-next-hint"><kbd>↵</kbd><span class="play">▶</span></span>
				</span>
				<PotentialStrip best={recap.personalBest} height="10px" gap="3px" />
			</button>
		</div>

		<div class="ledger">
			{#each items as item (item.itemId)}
				<div class="ledger-row">
					<span class="mark" style={`color:${markColor(item.result)}`}>{mark(item.result)}</span>
					<span class="answer-es" style={`color:${answerColor(item.result)}`}>{item.answerEs}</span>
					<span class="answer-en">{item.answerEn}</span>
					<ClueReached sentenceIndex={clueSentenceIndex(item)} color={clueColor(item.result)} />
					<span class="match">{MATCH_GLYPH[item.matchType] ?? ''}</span>
					<button
						type="button"
						class="save"
						class:saved={item.saved}
						disabled={item.saved || savingId === item.itemId}
						onclick={() => saveWord(item)}
						aria-label={item.saved ? m.triviaWordSaved() : m.triviaSaveWord()}
					>
						{item.saved ? '✓' : '+'}
					</button>
				</div>
			{/each}
		</div>
	{/if}
</main>

<style>
	.recap {
		--dim: color-mix(in srgb, var(--sub-color) 35%, var(--text-color));
		--rule: color-mix(in srgb, var(--sub-color) 25%, var(--bg-color));
		flex: 1 1 auto;
		min-width: 0;
		display: flex;
		flex-direction: column;
		gap: 1.375rem;
		max-width: 58rem;
		margin: 0 auto;
		padding: 1.875rem 2.25rem 3rem;
		background: var(--bg-color);
	}

	.head {
		display: flex;
		flex-direction: column;
		gap: 0.375rem;
	}

	.eyebrow {
		display: flex;
		align-items: center;
		gap: 0.5rem;
		font-family: var(--font-mono);
		font-size: 0.65625rem;
		letter-spacing: 0.1em;
		text-transform: uppercase;
		color: var(--sub-color);
	}

	.diamond {
		width: 7px;
		height: 7px;
		flex: none;
		background: var(--sub-color);
		transform: rotate(45deg);
	}

	.eyebrow .diamond {
		background: var(--sub-color);
	}

	.score {
		display: flex;
		align-items: baseline;
		gap: 1rem;
	}

	.count {
		font-family: var(--font-display);
		font-size: 2.5rem;
		font-weight: 400;
		line-height: 1;
	}

	.best {
		font-family: var(--font-mono);
		font-size: 1rem;
		font-weight: 600;
		color: var(--sub-color);
	}

	.best.new-best {
		color: var(--label-number);
	}

	.delta {
		font-family: var(--font-mono);
		font-size: 1rem;
		font-weight: 600;
		color: var(--label-number);
	}

	.chain {
		display: grid;
		grid-template-columns: minmax(0, 1fr) 28px minmax(0, 1fr);
		align-items: center;
		gap: 0.75rem;
	}

	.chain-side {
		display: flex;
		flex-direction: column;
		gap: 0.4375rem;
	}

	.chain-side .diamond {
		background: var(--main-color);
	}

	.arrow {
		text-align: center;
		padding-top: 1rem;
		font-family: var(--font-mono);
		font-size: 0.875rem;
		color: var(--sub-color);
	}

	.chain-next {
		display: flex;
		flex-direction: column;
		gap: 0.4375rem;
		padding: 0;
		border: 0;
		background: none;
		color: var(--text-color);
		text-align: left;
		font: inherit;
		cursor: pointer;
	}

	.chain-next-top {
		display: flex;
		align-items: center;
		justify-content: space-between;
		width: 100%;
	}

	.chain-next-left {
		display: flex;
		align-items: center;
		gap: 0.375rem;
		font-family: var(--font-mono);
		font-size: 0.625rem;
		color: var(--main-color);
	}

	.chain-next-left .diamond {
		background: var(--main-color);
	}

	.chain-next-hint {
		display: flex;
		align-items: center;
		gap: 0.375rem;
	}

	.chain-next-hint kbd {
		padding: 1px 5px;
		border: 1px solid var(--sub-color);
		border-radius: 3px;
		font-family: var(--font-mono);
		font-size: 0.59375rem;
		color: color-mix(in srgb, var(--sub-color) 80%, var(--bg-color));
	}

	.chain-next-hint .play {
		font-size: 0.75rem;
		color: var(--main-color);
	}

	.chain-next :global(.strip) {
		width: 100%;
		padding: 3px;
		margin: -3px;
		border: 1.5px dashed var(--main-color);
		border-radius: 3px;
	}

	.chain-next:hover :global(.strip) {
		border-style: solid;
		background: color-mix(in srgb, var(--main-color) 7%, transparent);
	}

	.ledger {
		display: flex;
		flex-direction: column;
		border-top: 1px solid var(--rule);
	}

	.ledger-row {
		display: grid;
		grid-template-columns: 18px minmax(0, 1fr) minmax(0, 1fr) 56px 18px 24px;
		align-items: center;
		gap: 0.875rem;
		padding: 0.5rem 0;
		border-bottom: 1px solid var(--rule);
	}

	.mark {
		font-family: var(--font-mono);
		font-size: 0.6875rem;
		font-weight: 600;
	}

	.answer-es {
		overflow: hidden;
		font-family: var(--font-body);
		font-style: italic;
		font-size: 1.0625rem;
		text-overflow: ellipsis;
		white-space: nowrap;
	}

	.answer-en {
		overflow: hidden;
		font-size: 0.875rem;
		color: var(--sub-color);
		text-overflow: ellipsis;
		white-space: nowrap;
	}

	.match {
		text-align: center;
		font-family: var(--font-mono);
		font-size: 0.75rem;
		font-weight: 600;
		color: var(--sub-color);
	}

	.save {
		display: grid;
		width: 22px;
		height: 22px;
		place-items: center;
		border: 1px solid var(--main-color);
		border-radius: 3px;
		background: transparent;
		font-family: var(--font-mono);
		font-size: 0.6875rem;
		font-weight: 600;
		color: var(--main-color);
		cursor: pointer;
	}

	.save:disabled {
		cursor: default;
	}

	.save.saved {
		background: var(--main-color);
		color: var(--bg-color);
	}

	@media (max-width: 700px) {
		.recap {
			gap: 1.25rem;
			padding: 1.25rem 1rem 2rem;
		}

		.chain {
			grid-template-columns: 1fr;
			grid-template-areas: 'side' 'arrow' 'next';
		}

		.chain-side {
			grid-area: side;
		}
		.arrow {
			grid-area: arrow;
			transform: rotate(90deg);
			padding: 0;
		}
		.chain-next {
			grid-area: next;
		}

		.ledger-row {
			grid-template-columns: 18px minmax(0, 1fr) 56px 18px 24px;
			grid-template-areas: 'mark es clue match save' '. en en en en';
			row-gap: 0.25rem;
		}
		.mark {
			grid-area: mark;
		}
		.answer-es {
			grid-area: es;
			white-space: normal;
		}
		.answer-en {
			grid-area: en;
			white-space: normal;
		}
		:global(.ledger-row .clue-reached) {
			grid-area: clue;
		}
		.match {
			grid-area: match;
		}
		.save {
			grid-area: save;
		}
	}
</style>
