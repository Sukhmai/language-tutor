<script lang="ts">
	import { onMount } from 'svelte';
	import { deserialize } from '$app/forms';
	import { page } from '$app/state';
	import { getLocale } from '$lib/paraglide/runtime.js';
	import { m } from '$lib/paraglide/messages.js';
	import { acctPrompt } from '$lib/acctPrompt.svelte';
	import NextSetCard from '$lib/practice/NextSetCard.svelte';
	import {
		hasProductionCorrection,
		productionFeedbackState
	} from '$lib/practice/productionFeedback';
	import SessionArc, { type ArcItem } from '$lib/SessionArc.svelte';
	import StrengthChip from '$lib/StrengthChip.svelte';
	import type { ProductionAttempt } from '$lib/gen/vocab/v1/vocab_pb';
	import type { PageData } from './$types';

	let { data }: { data: PageData } = $props();

	const recap = $derived(data.recap);
	const words = $derived(recap?.words ?? []);
	let refreshedProduction = $state<{ sessionId: string; attempt: ProductionAttempt } | undefined>();
	const productionResult = $derived(
		refreshedProduction?.sessionId === recap?.sessionId
			? refreshedProduction.attempt
			: recap?.productionAttempt
	);
	let productionPolling = $state(false);
	let activePoll: AbortController | undefined;

	function isProductionPending(attempt: ProductionAttempt | undefined): boolean {
		return attempt?.status === 'queued' || attempt?.status === 'grading';
	}

	function waitForNextPoll(signal: AbortSignal): Promise<void> {
		return new Promise((resolve) => {
			const timeout = window.setTimeout(resolve, 2000);
			signal.addEventListener(
				'abort',
				() => {
					window.clearTimeout(timeout);
					resolve();
				},
				{ once: true }
			);
		});
	}

	async function pollProduction(attemptId: string, automatic = false) {
		if (attemptId === '') return;
		activePoll?.abort();
		const controller = new AbortController();
		activePoll = controller;
		productionPolling = true;
		const sessionId = recap?.sessionId;

		try {
			const checks = automatic ? 30 : 1;
			for (let i = 0; i < checks && !controller.signal.aborted; i += 1) {
				const formData = new FormData();
				formData.set('productionAttemptId', attemptId);
				const response = await fetch('?/getProductionAttempt', {
					method: 'POST',
					body: formData,
					signal: controller.signal
				});
				const result = deserialize(await response.text());
				if (controller.signal.aborted || recap?.sessionId !== sessionId) return;
				if (result.type !== 'success') return;

				const attempt = (result.data as { attempt?: ProductionAttempt }).attempt;
				if (!attempt || attempt.id !== attemptId) return;
				refreshedProduction = { sessionId: sessionId ?? '', attempt };
				if (!isProductionPending(attempt) || i === checks - 1) return;
				await waitForNextPoll(controller.signal);
			}
		} catch (error) {
			if (!(error instanceof DOMException && error.name === 'AbortError')) return;
		} finally {
			if (activePoll === controller) {
				activePoll = undefined;
				productionPolling = false;
			}
		}
	}

	$effect(() => {
		const sessionId = recap?.sessionId;
		const attempt = recap?.productionAttempt;
		activePoll?.abort();
		productionPolling = false;

		if (sessionId && attempt && isProductionPending(attempt)) {
			void pollProduction(attempt.id, true);
		}

		return () => activePoll?.abort();
	});

	// Finishing a set is a natural moment to ask a guest to keep their
	// progress -- acctPrompt applies its own once-per-tab / backoff guards.
	onMount(() => {
		if (recap?.found && recap.completedAt && !page.data.hasAccount) {
			acctPrompt.maybeShow({
				hasAccount: false,
				pathname: page.url.pathname,
				threadCount: 0,
				dueCount: 0,
				trigger: 'practice_complete'
			});
		}
	});

	// A set with no completed_at is still being answered. The recap manifest and
	// reviewed sentences would spoil the remaining prompts, so hold them back and
	// reuse the hub's resume card (NextSetCard) instead.
	const inProgress = $derived(!!recap?.found && !recap.completedAt);

	// The rhythm (from the practice layout load) counts every session created
	// today, the in-progress one included, so its last row's setCount is this
	// active set's place in today's log -- matching the hub's resume label.
	const setsToday = $derived(data.rhythm?.days?.at(-1)?.setCount ?? 0);

	const arcItems = $derived<ArcItem[]>(
		words.map((w) => ({
			section: w.section,
			completed: true,
			outcome: w.outcome === 'wrong' ? 'wrong' : 'correct'
		}))
	);

	const relativeFormatter = $derived(new Intl.RelativeTimeFormat(getLocale(), { numeric: 'always' }));
	const UNITS: [Intl.RelativeTimeFormatUnit, number][] = [
		['day', 86400000],
		['hour', 3600000],
		['minute', 60000]
	];
	function relative(rfc3339: string): string {
		const t = new Date(rfc3339).getTime();
		if (!Number.isFinite(t)) return '';
		const delta = t - Date.now();
		for (const [unit, ms] of UNITS) {
			if (Math.abs(delta) >= ms) return relativeFormatter.format(Math.round(delta / ms), unit);
		}
		return relativeFormatter.format(Math.round(delta / 60000), 'minute');
	}

	function durationLabel(seconds: number): string {
		if (seconds <= 0) return '';
		const m = Math.floor(seconds / 60);
		const s = seconds % 60;
		return m > 0 ? `${m}m ${s}s` : `${s}s`;
	}

	const strengthRank: Record<string, number> = {
		new: 0,
		learning: 1,
		familiar: 2,
		strong: 3,
		known: 4
	};

	function arrow(w: { strengthFrom: string; strengthTo: string }): string {
		const from = strengthRank[w.strengthFrom] ?? 0;
		const to = strengthRank[w.strengthTo] ?? 0;
		if (to > from) return '↑';
		if (to < from) return '↓';
		return '·';
	}

	// Split the saved sentence around the target word. Offsets are rune
	// offsets into example_sentence (see word_contexts), so iterate by code
	// point rather than by UTF-16 unit.
	function sentenceParts(w: {
		exampleSentence: string;
		exampleSentenceStart: number;
		exampleSentenceEnd: number;
	}): { before: string; target: string; after: string } {
		const chars = [...w.exampleSentence];
		const { exampleSentenceStart: start, exampleSentenceEnd: end } = w;
		if (end <= start || start < 0 || end > chars.length) {
			return { before: w.exampleSentence, target: '', after: '' };
		}
		return {
			before: chars.slice(0, start).join(''),
			target: chars.slice(start, end).join(''),
			after: chars.slice(end).join('')
		};
	}
</script>

<main class="recap">
	{#if !recap?.found}
		<p class="missing">{m.practiceRecapMissing()}</p>
	{:else if inProgress}
		<NextSetCard active={data.activeSession} preview={undefined} setNumber={setsToday} />
	{:else}
		<section class="head">
			<div class="head-top">
				<div class="titles">
					<p class="eyebrow">
						{m.practiceRecapEyebrow()}
						{#if recap.durationSeconds > 0}
							· {durationLabel(recap.durationSeconds)}
						{/if}
					</p>
				</div>
				<div class="head-arc">
					<SessionArc items={arcItems} size="recap" variant="historical" />
				</div>
			</div>

			<div class="manifest">
				{#each words as w (w.userWordId + w.lemma)}
					<div class="row" class:wrong={w.outcome === 'wrong'}>
						<span
							class="lemma"
							class:right={w.outcome !== 'wrong'}
							class:missed={w.outcome === 'wrong'}
						>
							{w.lemma}
						</span>
						<span class="source">{w.sourceTitle}</span>
						<span class="transition">
							<StrengthChip status={w.strengthFrom} />
							<span class="arrow" class:down={arrow(w) === '↓'}>{arrow(w)}</span>
							<StrengthChip status={w.strengthTo} />
						</span>
						<span class="next" class:soon={w.outcome === 'wrong'}>
							{#if w.nextReviewAt === ''}
								{m.vocabNotScheduledLabel()}
							{:else}
								{relative(w.nextReviewAt)}
							{/if}
						</span>
					</div>
				{/each}
			</div>

		</section>

		{#if productionFeedbackState(productionResult) !== 'hidden'}
			<section
				class="production-result"
				aria-labelledby="production-result-title"
				aria-live="polite"
				aria-busy={productionPolling}
			>
				{#if productionResult && productionFeedbackState(productionResult) === 'graded'}
					<div class="production-score">
						<h2 id="production-result-title">{m.practiceProductionResultLabel()}</h2>
						<strong>{productionResult.totalPoints} / 5</strong>
					</div>
					<p class="production-feedback">{productionResult.feedback}</p>
					<div class="production-bonuses">
						{#if productionResult.taskFulfilled}<span>{m.practiceProductionTaskMet()}</span>{/if}
						{#if productionResult.detailBonus}<span>{m.practiceProductionDetailBonus()}</span>{/if}
						{#if productionResult.ambitionBonus}<span>{m.practiceProductionAmbitionBonus()}</span>{/if}
					</div>
					{#if productionResult.answer}
						<div class="production-answer">
							<span>{m.practiceProductionAnswerLabel()}</span>
							<p>{productionResult.answer}</p>
						</div>
					{/if}
					{#if hasProductionCorrection(productionResult)}
						<div class="production-correction">
							<span>{m.practiceProductionCorrection()}</span>
							<p>{productionResult.correction}</p>
						</div>
					{/if}
				{:else if productionFeedbackState(productionResult) === 'failed'}
					<h2 id="production-result-title">{m.practiceProductionResultLabel()}</h2>
					<p class="production-feedback">{m.practiceProductionFailed()}</p>
				{:else}
					<h2 id="production-result-title">{m.practiceProductionResultLabel()}</h2>
					<p class="production-feedback">{m.practiceProductionPending()}</p>
					<button
						type="button"
						class="production-check"
						disabled={productionPolling}
						onclick={() => pollProduction(productionResult?.id ?? '')}
					>
						{productionPolling
							? m.practiceProductionChecking()
							: m.practiceProductionCheckAgain()}
					</button>
				{/if}
			</section>
		{/if}

		{#if words.length > 0}
			<section class="reviewed" aria-label={m.vocabLabel()}>
				<p class="section-eyebrow">{m.practiceRecapReviewedHeading()}</p>
				<ul class="sentences">
					{#each words as w (w.userWordId + w.lemma)}
						{@const parts = sentenceParts(w)}
						<li>
							<a
								class="sentence-row"
								class:wrong={w.outcome === 'wrong'}
								href={`/vocab/${encodeURIComponent(w.userWordId)}`}
							>
								{#if parts.target !== ''}
									<span class="sentence"
										>{parts.before}<span class="target">{parts.target}</span>{parts.after}</span
									>
								{:else if w.exampleSentence !== ''}
									<span class="sentence">{w.exampleSentence}</span>
								{:else}
									<span class="sentence"><span class="target">{w.lemma}</span></span>
								{/if}
							</a>
						</li>
					{/each}
				</ul>
			</section>
		{/if}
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
		gap: 2.25rem;
		max-width: 58rem;
		margin: 0 auto;
		padding: 2.75rem 2.25rem 3rem;
		background: var(--bg-color);
	}

	.head {
		display: flex;
		flex-direction: column;
		gap: 1.25rem;
		padding: 1.75rem 1.875rem;
		border: 1px solid var(--main-color);
		background: color-mix(in srgb, var(--sub-alt-color) 42%, var(--bg-color));
	}

	.head-top {
		display: flex;
		align-items: flex-start;
		justify-content: space-between;
		gap: 1.5rem;
	}

	.titles {
		display: flex;
		flex-direction: column;
		gap: 0.4rem;
	}

	.eyebrow {
		margin: 0;
		font-family: var(--font-mono);
		font-size: 0.625rem;
		letter-spacing: 0.14em;
		text-transform: uppercase;
		color: var(--main-color);
	}

	.head-arc {
		flex: 0 0 168px;
		display: flex;
		align-items: center;
		padding-top: 0.5rem;
	}

	.manifest {
		display: flex;
		flex-direction: column;
	}

	.row {
		display: flex;
		align-items: center;
		gap: 1rem;
		padding: 0.5625rem 0;
		border-bottom: 1px solid var(--rule);
	}

	.lemma {
		width: 8.5rem;
		flex: 0 0 auto;
		font-family: var(--font-display);
		font-size: 1rem;
		color: var(--text-color);
	}

	.lemma.right {
		/* Match how "correct" is coloured everywhere else (quiz correct-option,
		   StudyPoolCommit, MovementSummary): --label-number green, not the
		   theme accent. In warm-accent themes (linen/ember/codex) --main-color
		   sits in the same hue family as --error-color, making right vs missed
		   nearly indistinguishable. */
		color: var(--label-number);
	}

	.lemma.missed {
		color: var(--error-color);
	}

	.source {
		flex: 1;
		min-width: 0;
		font-family: var(--font-body);
		font-size: 0.8125rem;
		color: var(--sub-color);
		overflow: hidden;
		text-overflow: ellipsis;
		white-space: nowrap;
	}

	.transition {
		display: inline-flex;
		align-items: center;
		gap: 0.375rem;
		width: 12.5rem;
		flex: 0 0 auto;
	}

	.arrow {
		font-family: var(--font-mono);
		font-size: 0.625rem;
		color: var(--dim);
	}

	.arrow.down {
		color: var(--error-color);
	}

	.next {
		width: 5.5rem;
		flex: 0 0 auto;
		text-align: right;
		font-family: var(--font-mono);
		font-size: 0.5625rem;
		letter-spacing: 0.04em;
		text-transform: uppercase;
		color: var(--sub-color);
	}

	.next.soon {
		color: var(--error-color);
	}

	.production-result {
		display: flex;
		flex-direction: column;
		gap: 0.75rem;
		padding: 1.375rem 1.5rem;
		border-block: 1px solid color-mix(in srgb, var(--main-color) 45%, var(--rule));
		background: color-mix(in srgb, var(--main-color) 5%, var(--bg-color));
	}

	.production-result h2,
	.production-result p {
		margin: 0;
	}

	.production-result h2 {
		font-family: var(--font-mono);
		font-size: 0.625rem;
		font-weight: 400;
		letter-spacing: 0.14em;
		text-transform: uppercase;
		color: var(--sub-color);
	}

	.production-score {
		display: flex;
		align-items: baseline;
		justify-content: space-between;
		gap: 1rem;
	}

	.production-score strong {
		font-family: var(--font-display);
		font-size: 1.5rem;
		font-weight: 500;
		color: var(--main-color);
	}

	.production-feedback {
		max-width: 46rem;
		font-family: var(--font-body);
		font-size: 1rem;
		line-height: 1.65;
		color: var(--text-color);
		text-wrap: pretty;
	}

	.production-bonuses {
		display: flex;
		flex-wrap: wrap;
		gap: 0.375rem;
	}

	.production-bonuses span {
		padding: 0.1875rem 0.5rem;
		border: 1px solid var(--rule);
		border-radius: 999px;
		font-family: var(--font-mono);
		font-size: 0.5625rem;
		color: var(--main-color);
	}

	.production-answer,
	.production-correction {
		margin-top: 0.125rem;
		padding-top: 0.75rem;
		border-top: 1px solid var(--rule);
	}

	.production-answer > span,
	.production-correction > span {
		font-family: var(--font-mono);
		font-size: 0.5625rem;
		letter-spacing: 0.1em;
		text-transform: uppercase;
		color: var(--sub-color);
	}

	.production-answer p,
	.production-correction p {
		margin-top: 0.375rem;
		font-family: var(--font-body);
		font-size: 1rem;
		line-height: 1.6;
		color: var(--text-color);
	}

	.production-check {
		align-self: flex-start;
		padding: 0.125rem 0;
		border: 0;
		border-bottom: 1px solid currentColor;
		font: 0.6875rem var(--font-mono);
		color: var(--main-color);
		background: transparent;
		cursor: pointer;
	}

	.production-check:focus-visible {
		outline: 2px solid var(--main-color);
		outline-offset: 4px;
	}

	.production-check:disabled {
		opacity: 0.55;
		cursor: wait;
	}

	.reviewed {
		display: flex;
		flex-direction: column;
		gap: 0.875rem;
	}

	.section-eyebrow {
		margin: 0;
		font-family: var(--font-mono);
		font-size: 0.625rem;
		letter-spacing: 0.14em;
		text-transform: uppercase;
		color: var(--sub-color);
	}

	.sentences {
		list-style: none;
		margin: 0;
		padding: 0;
		display: flex;
		flex-direction: column;
	}

	.sentence-row {
		display: block;
		padding: 0.6875rem 0;
		border-bottom: 1px solid var(--rule);
		text-decoration: none;
	}

	.sentences li:last-child .sentence-row {
		border-bottom: none;
	}

	.sentence {
		font-family: var(--font-body);
		font-size: 1.0625rem;
		line-height: 1.7;
		color: var(--text-color);
		text-wrap: pretty;
	}

	.target {
		font-weight: 600;
		color: var(--main-color);
	}

	.sentence-row.wrong .target {
		color: var(--error-color);
		/* Hue-independent "wrong" affordance: in warm-accent themes
		   (linen/ember/codex) --error-color sits close to the default
		   --main-color, so the colour swap alone isn't legible. */
		text-decoration: underline wavy var(--error-color);
		text-underline-offset: 2px;
	}

	.sentence-row:hover .target {
		text-decoration: underline;
		text-underline-offset: 2px;
	}

	.sentence-row.wrong:hover .target {
		text-decoration-style: solid;
	}

	.missing {
		font-family: var(--font-display);
		font-style: italic;
		color: var(--sub-color);
	}

	@media (max-width: 700px) {
		.recap {
			gap: 1.5rem;
			padding: 1.25rem 1rem calc(120px + env(safe-area-inset-bottom, 0));
		}

		.head {
			padding: 1.125rem;
		}

		.production-result {
			padding: 1.125rem;
		}

		.head-top {
			flex-direction: column;
			gap: 0.75rem;
		}

		.head-arc {
			flex-basis: auto;
			width: 100%;
			padding-top: 0;
		}

		/* Drop the desktop rem widths so the row reflows to content instead of
		   wrapping at hard-coded columns: lemma + next on line 1 (next
		   right-aligned), transition chips size to content and wrap as needed,
		   source on its own full-width line. */
		.row {
			flex-wrap: wrap;
			gap: 0.375rem 0.75rem;
		}

		.lemma {
			width: auto;
		}

		.transition {
			width: auto;
			flex: 1 1 auto;
		}

		.next {
			width: auto;
			margin-left: auto;
		}

		.source {
			order: 3;
			flex-basis: 100%;
		}
	}
</style>
