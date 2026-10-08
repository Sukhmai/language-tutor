<script lang="ts">
	import { onMount, untrack } from 'svelte';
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
	import TierGlyph from '$lib/practice/TierGlyph.svelte';
	import VocabWord from '$lib/VocabWord.svelte';
	import { BeginNextSet } from '$lib/practice/beginNextSet.svelte';
	import { passageColorVar } from '$lib/passageColor';
	import { masteryEventKind } from '$lib/masteryEvent';
	import { ReviewMode } from '$lib/gen/vocab/v1/vocab_pb';
	import type {
		PracticeRecapWord,
		PracticeReviewItem,
		ProductionAttempt
	} from '$lib/gen/vocab/v1/vocab_pb';
	import type { PageData } from './$types';

	let { data }: { data: PageData } = $props();

	const recap = $derived(data.recap);
	const words = $derived(recap?.words ?? []);
	const reviewItems = $derived(recap?.reviewItems ?? []);

	function reviewTypeLabel(item: PracticeReviewItem): string {
		const source = item.itemType === 'production' ? 'free_composition' : 'scheduled_review';
		switch (masteryEventKind('', source, item.mode)) {
			case 'production':
				return m.vocabReviewTypeProduction();
			case 'recognition':
				return m.vocabReviewTypeRecognition();
			case 'typed_recognition':
				return m.vocabReviewTypeTypedRecognition();
			case 'recall':
				return m.vocabReviewTypeRecall();
			default:
				return m.vocabReviewTypeOther();
		}
	}

	function latencyLabel(ms: number): string {
		return ms > 0 ? `${(ms / 1000).toFixed(1)}s` : '';
	}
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

	// The review week run counts every session created today, the in-progress
	// one included, so today's setCount is this active set's place in today's
	// log.
	const setsToday = $derived(data.progress?.weekRun?.currentWeek?.days.at(-1)?.setCount ?? 0);

	// One row per exercise, in presentation order (never re-sorted or grouped),
	// left-joined to its word by userWordId. A word with several exercises
	// yields several rows; only the first carries the word-level mastery pills
	// and "Next" value, later ones read as continuations.
	type RecapRow = {
		item: PracticeReviewItem;
		word?: PracticeRecapWord;
		isFirstForWord: boolean;
		isContinuation: boolean;
	};

	const rows = $derived.by<RecapRow[]>(() => {
		const wordById = new Map<string, PracticeRecapWord>();
		for (const w of words) {
			if (w.userWordId !== '' && !wordById.has(w.userWordId)) wordById.set(w.userWordId, w);
		}
		const seen = new Set<string>();
		const out: RecapRow[] = [];
		for (const item of reviewItems) {
			// Production rows whose attempt is still hidden are omitted, as today.
			if (
				item.itemType === 'production' &&
				productionFeedbackState(productionResult) === 'hidden'
			) {
				continue;
			}
			const wid = item.userWordId;
			const isFirstForWord = wid === '' || !seen.has(wid);
			if (wid !== '') seen.add(wid);
			out.push({
				item,
				word: wid !== '' ? wordById.get(wid) : undefined,
				isFirstForWord,
				isContinuation: wid !== '' && !isFirstForWord
			});
		}
		return out;
	});

	// Open rows, keyed by item.position. Seeded once per set -- every missed
	// exercise expanded -- and re-seeded only when the rail switches sets, so a
	// production grade landing mid-view (which grows `rows`) never wipes the
	// learner's manual toggles.
	let open = $state<Set<number>>(new Set());
	let seededFor: string | undefined;
	$effect(() => {
		const id = recap?.sessionId;
		if (id === seededFor) return;
		seededFor = id;
		const seeded = untrack(() => rows);
		open = new Set(seeded.filter((r) => !r.item.correct).map((r) => r.item.position));
	});

	const openCount = $derived(open.size);
	const allOpen = $derived(rows.length > 0 && openCount === rows.length);
	const allClosed = $derived(openCount === 0);
	const correctCount = $derived(words.filter((w) => w.outcome !== 'wrong').length);

	function toggle(position: number) {
		const next = new Set(open);
		if (next.has(position)) next.delete(position);
		else next.add(position);
		open = next;
	}
	// The header is a div (the word inside it is a link, which a <button>
	// can't contain), so a click on its non-interactive parts toggles too.
	// Keyboard users get the same action from the .row-toggle button.
	function toggleFromHeader(event: MouseEvent, position: number) {
		if ((event.target as HTMLElement).closest('a, button')) return;
		toggle(position);
	}
	function setAll(on: boolean) {
		open = on ? new Set(rows.map((r) => r.item.position)) : new Set();
	}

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

	function rowMark(r: RecapRow): '' | 'up' | 'wrong' {
		if (!r.item.correct) return 'wrong';
		if (r.isFirstForWord && r.word && arrow(r.word) === '↑') return 'up';
		return '';
	}

	const timeFmt = $derived(
		new Intl.DateTimeFormat(getLocale(), {
			hour: '2-digit',
			minute: '2-digit',
			hour12: false,
			timeZone: data.timezone
		})
	);

	// --- chain: finished arc -> next set's empty arc -----------------------
	const beginNextSet = new BeginNextSet();
	const hasNext = $derived(!!data.nextSetPreview?.available);
	const nextSetNumber = $derived(setsToday + 1);
	const nextItems = $derived<ArcItem[]>(
		(data.nextSetPreview?.items ?? []).map((i) => ({ section: i.section }))
	);

</script>

<main class="recap">
	{#if !recap?.found}
		<p class="missing">{m.practiceRecapMissing()}</p>
	{:else if inProgress}
		<NextSetCard active={data.activeSession} preview={undefined} setNumber={setsToday} />
	{:else}
		<section class="head">
			<p class="eyebrow">
				<i style={`background:var(${passageColorVar(recap.anchorTextId)})`}></i>
				<span class="eyebrow-title">{recap.anchorTitle || m.practiceArcFocusGeneric()}</span>
				<span class="eyebrow-time">
					{timeFmt.format(new Date(recap.createdAt))}
					{#if recap.durationSeconds > 0}
						· {durationLabel(recap.durationSeconds)}
					{/if}
				</span>
			</p>
			<p class="score-line">
				<span class="score">{correctCount}/{words.length}</span>
				<span class="moved">↑{recap.movedCount}</span>
			</p>

			<div class="chain">
				<div class="chain-side">
					<span class="chain-label">{m.practiceSetRowLabel({ n: setsToday })}</span>
					<SessionArc items={arcItems} size="chain" variant="historical" />
				</div>
				<span class="chain-arrow" aria-hidden="true">→</span>
				{#if hasNext}
					<button
						type="button"
						class="chain-side chain-next"
						aria-busy={beginNextSet.inFlight}
						onclick={beginNextSet.begin}
					>
						<span class="chain-label">
							<i style={`background:var(${passageColorVar(data.nextSetPreview?.anchorTextId)})`}></i>
							{m.practiceSetRowLabel({ n: nextSetNumber })}
							<kbd>↵</kbd>
							<span class="play">▶</span>
						</span>
						<SessionArc items={nextItems} size="chain" variant="empty" />
					</button>
				{:else}
					<span class="chain-done" aria-hidden="true">✓</span>
				{/if}
			</div>

			<div class="ledger">
				<div class="control-line">
					<span class="open-count">
						{#if openCount === 0}
							{m.practiceRecapExerciseCount({ total: rows.length })}
						{:else}
							{m.practiceRecapOpenCount({ open: openCount, total: rows.length })}
						{/if}
					</span>
					<div class="controls">
						<button
							type="button"
							class="control-btn"
							disabled={allOpen}
							onclick={() => setAll(true)}>{m.practiceRecapExpandAll()}</button
						>
						<span class="sep" aria-hidden="true">·</span>
						<button
							type="button"
							class="control-btn"
							disabled={allClosed}
							onclick={() => setAll(false)}>{m.practiceRecapCollapseAll()}</button
						>
					</div>
				</div>

				{#each rows as r (r.item.position)}
					{@const item = r.item}
					{@const word = r.word}
					{@const isOpen = open.has(item.position)}
					{@const isProduction = item.itemType === 'production'}
					{@const isRecall = !isProduction && item.mode === ReviewMode.RECALL}
					{@const missed = !item.correct}
					{@const detailId = `recap-detail-${item.position}`}
					{@const mark = rowMark(r)}
					{@const said = isProduction
						? productionResult?.answer || item.submittedAnswer
						: item.submittedAnswer}
					<div class="exercise-row" class:open={isOpen}>
						<!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_static_element_interactions -->
						<div class="row-header" onclick={(event) => toggleFromHeader(event, item.position)}>
							<span class="c-mark mark" class:up={mark === 'up'} class:wrong={mark === 'wrong'}>
								{#if mark === 'up'}↑{:else if mark === 'wrong'}✕{/if}
							</span>
							<span class="c-word">
								{#if r.isContinuation}<span class="cont" aria-hidden="true">↳</span>{/if}
								<VocabWord
									lemma={word?.lemma ?? item.lemma}
									userWordId={item.userWordId}
									tone={missed ? 'missed' : 'right'}
								/>
							</span>
							<button
								type="button"
								class="row-toggle"
								aria-expanded={isOpen}
								aria-controls={detailId}
								onclick={() => toggle(item.position)}
							>
								<span class="c-exercise ex-type" class:production={isProduction}
									>{reviewTypeLabel(item)}</span
								>
								<span class="c-tier">
									{#if r.isFirstForWord && word}
										<TierGlyph tier={word.strengthTo} missed={mark === 'wrong'} />
									{/if}
								</span>
								<span class="c-next next" class:soon={missed}>
									{#if r.isFirstForWord && word}
										{#if word.nextReviewAt === ''}
											{m.vocabNotScheduledLabel()}
										{:else}
											{relative(word.nextReviewAt)}
										{/if}
									{/if}
								</span>
								<span class="c-caret caret" class:open={isOpen} aria-hidden="true">▸</span>
							</button>
						</div>

						{#if isOpen}
							<div class="detail" id={detailId}>
								<span class="label prompt-label"
									>{isProduction ? m.practiceRecapDetailTask() : m.practiceRecapDetailPrompt()}</span
								>
								<p class="prompt" class:italic={!isRecall}>
									{#if isRecall}
										{item.promptBefore}<span
											class="blank"
											class:filled={item.correct && item.submittedAnswer !== ''}
											>{item.correct && item.submittedAnswer !== ''
												? item.submittedAnswer
												: '——'}</span
										>{item.promptAfter}
									{:else if isProduction}
										{m.practiceProductionPrompt()}
									{:else}
										{item.promptBefore}
									{/if}
								</p>

								<span class="label"
									>{isProduction
										? m.practiceRecapDetailWrote()
										: m.practiceRecapDetailAnswer()}</span
								>
								<div class="answers">
									<span class="ans-you" class:wrong={missed}
										>{said !== '' ? said : m.practiceRecapNoAnswer()}</span
									>
									{#if !isProduction && missed && item.correctAnswer !== ''}
										<span class="ans-correct">{item.correctAnswer}</span>
									{/if}
								</div>

								{#if isProduction}
									{@const prodState = productionFeedbackState(productionResult)}
									<span class="label">{m.practiceRecapDetailCoach()}</span>
									<div class="coach">
										{#if productionResult && prodState === 'graded'}
											<p class="coach-feedback">{productionResult.feedback}</p>
											<div class="pills">
												<span class="pill">{productionResult.totalPoints} / 5</span>
												{#if productionResult.taskFulfilled}
													<span class="pill">{m.practiceProductionTaskMet()}</span>
												{/if}
												{#if productionResult.detailBonus}
													<span class="pill">{m.practiceProductionDetailBonus()}</span>
												{/if}
												{#if productionResult.ambitionBonus}
													<span class="pill">{m.practiceProductionAmbitionBonus()}</span>
												{/if}
											</div>
										{:else if prodState === 'failed'}
											<p class="coach-feedback">{m.practiceProductionFailed()}</p>
										{:else}
											<p class="coach-feedback">{m.practiceProductionPending()}</p>
											<button
												type="button"
												class="prod-check"
												disabled={productionPolling}
												onclick={() => pollProduction(productionResult?.id ?? '')}
											>
												{productionPolling
													? m.practiceProductionChecking()
													: m.practiceProductionCheckAgain()}
											</button>
										{/if}
									</div>

									{#if hasProductionCorrection(productionResult)}
										<span class="label">{m.practiceProductionCorrection()}</span>
										<p class="correction">{productionResult?.correction}</p>
									{/if}
								{/if}

								{#if word?.exampleSentence}
									<span class="label">{m.practiceRecapDetailSeenIn()}</span>
									<p class="seen-in">
										{word.exampleSentence}
										{#if word.sourceTitle}
											<span class="seen-in-title">{word.sourceTitle}</span>
										{/if}
									</p>
								{/if}

								<span class="label">{m.practiceRecapDetailLatency()}</span>
								<div class="answered-in">
									{#if !isProduction && latencyLabel(item.latencyMs)}
										<span class="latency">{latencyLabel(item.latencyMs)}</span>
									{/if}
								</div>
							</div>
						{/if}
					</div>
				{/each}
			</div>
		</section>

		<p class="footnote">{m.practiceRecapFootnote()}</p>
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
		gap: 1.5rem;
		max-width: 58rem;
		margin: 0 auto;
		padding: 2.75rem 2.25rem 3rem;
		background: var(--bg-color);
	}

	.head {
		display: flex;
		flex-direction: column;
		gap: 1.125rem;
		padding: 1.75rem 1.875rem 1.375rem;
		border: 1px solid var(--main-color);
		background: color-mix(in srgb, var(--sub-alt-color) 42%, var(--bg-color));
	}

	.eyebrow {
		margin: 0;
		display: flex;
		align-items: center;
		gap: 0.5rem;
		font-family: var(--font-mono);
		font-size: var(--text-label-sm);
		letter-spacing: var(--tracking-label);
		text-transform: uppercase;
		color: var(--sub-color);
	}

	.eyebrow i {
		width: 8px;
		height: 8px;
		flex: none;
		border-radius: var(--radius-xs);
	}

	.eyebrow-title {
		color: var(--text-color);
	}

	.eyebrow-time {
		color: var(--sub-color);
	}

	.score-line {
		margin: 0;
		display: flex;
		align-items: baseline;
		gap: 1rem;
	}

	.score {
		font-family: var(--font-display);
		font-size: var(--text-hero);
		line-height: 1;
	}

	.moved {
		font-family: var(--font-mono);
		font-size: var(--text-body);
		font-weight: 600;
		color: var(--success-color);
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
		padding: 0;
		border: 0;
		background: none;
		color: inherit;
		font: inherit;
		text-align: left;
	}

	.chain-label {
		display: flex;
		align-items: center;
		gap: 0.375rem;
		font-family: var(--font-mono);
		font-size: var(--text-label-sm);
		color: var(--main-color);
	}

	.chain-label i {
		width: 7px;
		height: 7px;
		flex: none;
		border-radius: var(--radius-xs);
	}

	.chain-next {
		cursor: pointer;
	}

	.chain-next .chain-label {
		justify-content: space-between;
		width: 100%;
	}

	.chain-next kbd {
		margin-left: auto;
		padding: 1px 5px;
		border: 1px solid var(--sub-color);
		border-radius: var(--radius-xs);
		font-family: var(--font-mono);
		font-size: var(--text-label-sm);
		color: color-mix(in srgb, var(--sub-color) 80%, var(--bg-color));
	}

	.chain-next .play {
		color: var(--main-color);
	}

	.chain-next[aria-busy='true'] {
		opacity: 0.7;
		pointer-events: none;
	}

	.chain-arrow {
		text-align: center;
		font-family: var(--font-mono);
		font-size: var(--text-body-md);
		color: var(--sub-color);
	}

	.chain-done {
		font-family: var(--font-mono);
		font-size: var(--text-body-md);
		font-weight: 600;
		color: var(--success-color);
	}

	.ledger {
		display: flex;
		flex-direction: column;
	}

	.control-line {
		display: flex;
		align-items: baseline;
		justify-content: space-between;
		gap: 1rem;
		padding: 0 0 0.5rem;
	}

	.open-count {
		font-family: var(--font-mono);
		font-size: var(--text-label-sm);
		letter-spacing: var(--tracking-label);
		text-transform: uppercase;
		color: color-mix(in srgb, var(--sub-color) 75%, var(--bg-color));
	}

	.controls {
		display: flex;
		align-items: baseline;
		gap: 0.75rem;
	}

	.control-btn {
		padding: 0;
		border: 0;
		background: none;
		font-family: var(--font-mono);
		font-size: var(--text-label-sm);
		letter-spacing: var(--tracking-label);
		text-transform: uppercase;
		color: var(--main-color);
		cursor: pointer;
		border-bottom: 1px solid transparent;
	}

	.control-btn:hover:not(:disabled) {
		border-bottom-color: currentColor;
	}

	.control-btn:disabled {
		color: color-mix(in srgb, var(--sub-color) 55%, var(--bg-color));
		cursor: default;
	}

	.control-btn:focus-visible {
		outline: var(--focus-ring);
		outline-offset: var(--focus-offset);
	}

	.sep {
		font-family: var(--font-mono);
		font-size: var(--text-label-sm);
		color: color-mix(in srgb, var(--sub-color) 55%, var(--bg-color));
	}

	/* Shared column geometry -- every exercise row uses this grid so the
	   columns line up. Headers are dropped per the design; the symbols (mark,
	   tier glyph) carry the meaning. */
	.c-mark {
		width: 18px;
		flex: 0 0 auto;
		font-family: var(--font-mono);
		font-size: var(--text-label-md);
		font-weight: 600;
	}
	.c-mark.up {
		color: var(--success-color);
	}
	.c-mark.wrong {
		color: var(--error-color);
	}
	.c-word {
		flex: 1;
		min-width: 0;
		display: flex;
		align-items: baseline;
		gap: 0.3rem;
	}
	.c-exercise {
		width: 5rem;
		flex: 0 0 auto;
	}
	.c-tier {
		width: 3.75rem;
		flex: 0 0 auto;
	}
	.c-next {
		width: 3.75rem;
		flex: 0 0 auto;
		text-align: right;
	}
	.c-caret {
		width: 0.75rem;
		flex: 0 0 auto;
	}

	.exercise-row {
		border-bottom: 1px solid var(--rule);
		background: transparent;
	}

	.exercise-row.open {
		background: color-mix(in srgb, var(--sub-alt-color) 55%, var(--bg-color));
	}

	.row-header {
		display: flex;
		align-items: center;
		gap: 1rem;
		padding: 0.5625rem 0.5rem 0.5625rem 0;
		cursor: pointer;
	}

	.row-header:hover {
		background: color-mix(in srgb, var(--main-color) 5%, transparent);
	}

	.row-toggle {
		display: flex;
		flex: none;
		align-items: center;
		gap: 1rem;
		padding: 0;
		border: 0;
		background: none;
		text-align: left;
		font: inherit;
		color: inherit;
		cursor: pointer;
	}

	.row-toggle:focus-visible {
		outline: var(--focus-ring);
		outline-offset: var(--focus-offset);
	}

	.c-word .cont {
		font-family: var(--font-mono);
		font-size: var(--text-label-sm);
		color: var(--sub-color);
	}

	.ex-type {
		font-family: var(--font-mono);
		font-size: var(--text-label-sm);
		letter-spacing: var(--tracking-label);
		text-transform: uppercase;
		color: var(--sub-color);
	}

	.ex-type.production {
		color: var(--main-color);
	}


	.next {
		font-family: var(--font-mono);
		font-size: var(--text-label-sm);
		letter-spacing: var(--tracking-label);
		text-transform: uppercase;
		color: var(--sub-color);
	}

	.next.soon {
		color: var(--error-color);
	}

	.caret {
		font-family: var(--font-mono);
		font-size: var(--text-label-sm);
		color: var(--sub-color);
		transition: transform 150ms ease;
	}

	.caret.open {
		transform: rotate(90deg);
	}

	.detail {
		display: grid;
		grid-template-columns: 5.5rem 1fr;
		gap: 0.5rem 1rem;
		/* 7.5rem Word column + 1rem gap: the rule hangs just past the lemma. */
		margin: 0 0 1.125rem 8.5rem;
		padding: 0.875rem 0 0 1.125rem;
		border-left: 1px solid color-mix(in srgb, var(--sub-color) 45%, var(--bg-color));
	}

	.label {
		font-family: var(--font-mono);
		font-size: var(--text-label-sm);
		letter-spacing: var(--tracking-label);
		text-transform: uppercase;
		color: var(--sub-color);
		padding-top: 0.2rem;
	}

	.prompt-label {
		padding-top: 0.35rem;
	}

	.prompt {
		margin: 0;
		font-family: var(--font-body);
		font-size: var(--text-title-sm);
		line-height: 1.65;
		color: var(--text-color);
		text-wrap: pretty;
	}

	.prompt.italic {
		font-style: italic;
	}

	.blank {
		font-weight: 600;
		color: var(--success-color);
	}

	.blank:not(.filled) {
		color: var(--sub-color);
	}

	.answers {
		display: flex;
		flex-wrap: wrap;
		align-items: baseline;
		gap: 0.375rem 0.875rem;
		font-family: var(--font-body);
		font-size: var(--text-body);
	}

	.ans-you {
		font-weight: 600;
		color: var(--success-color);
	}

	.ans-you.wrong {
		color: var(--error-color);
		text-decoration: underline wavy var(--error-color);
		text-underline-offset: 2px;
	}

	.ans-correct {
		font-weight: 600;
		color: var(--main-color);
	}

	.ans-correct::before {
		content: '\2192\00a0';
		color: var(--sub-color);
		font-weight: 400;
	}

	.coach {
		display: flex;
		flex-direction: column;
		gap: 0.5rem;
	}

	.coach-feedback {
		margin: 0;
		max-width: 38rem;
		font-family: var(--font-body);
		font-size: var(--text-body);
		line-height: 1.6;
		color: var(--text-color);
		text-wrap: pretty;
	}

	.pills {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		gap: 0.375rem;
	}

	.pill {
		padding: 0.1875rem 0.5rem;
		border: 1px solid color-mix(in srgb, var(--sub-color) 35%, var(--bg-color));
		border-radius: var(--radius-pill);
		font-family: var(--font-mono);
		font-size: var(--text-label-sm);
		color: var(--main-color);
	}

	.prod-check {
		align-self: flex-start;
		padding: 0.125rem 0;
		border: 0;
		border-bottom: 1px solid currentColor;
		font-family: var(--font-mono);
		font-size: var(--text-label-md);
		color: var(--main-color);
		background: transparent;
		cursor: pointer;
	}

	.prod-check:focus-visible {
		outline: var(--focus-ring);
		outline-offset: var(--focus-offset);
	}

	.prod-check:disabled {
		opacity: 0.55;
		cursor: wait;
	}

	.correction {
		margin: 0;
		font-family: var(--font-body);
		font-size: var(--text-body);
		line-height: 1.6;
		color: var(--text-color);
		text-wrap: pretty;
	}

	.seen-in {
		margin: 0;
		max-width: 38rem;
		font-family: var(--font-body);
		font-size: var(--text-body);
		font-style: italic;
		line-height: 1.6;
		color: color-mix(in srgb, var(--sub-color) 30%, var(--text-color));
		text-wrap: pretty;
	}

	.seen-in-title {
		display: block;
		margin-top: 0.25rem;
		font-family: var(--font-mono);
		font-size: var(--text-label-sm);
		font-style: normal;
		color: var(--sub-color);
	}

	.answered-in {
		display: flex;
		flex-wrap: wrap;
		align-items: baseline;
		justify-content: space-between;
		gap: 0.75rem;
	}

	.latency {
		font-family: var(--font-mono);
		font-size: var(--text-label-md);
		color: var(--main-color);
		font-variant-numeric: tabular-nums;
	}

	.footnote {
		margin: 0;
		font-family: var(--font-mono);
		font-size: var(--text-label-sm);
		letter-spacing: var(--tracking-label);
		text-transform: uppercase;
		color: color-mix(in srgb, var(--sub-color) 60%, var(--bg-color));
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

		.chain {
			grid-template-columns: 1fr 20px 1fr;
			gap: 0.5rem;
		}

		.row-header {
			flex-wrap: wrap;
			gap: 0.375rem 0.75rem;
		}

		.row-header .c-word {
			flex-basis: 8rem;
		}

		.row-toggle {
			flex: 1 1 auto;
			gap: 0.75rem;
		}

		.row-toggle .c-tier,
		.row-toggle .c-next {
			width: auto;
		}

		.row-toggle .c-next {
			margin-left: auto;
		}

		.detail {
			margin-left: 0;
			padding-left: 0.875rem;
			grid-template-columns: 1fr;
			gap: 0.25rem;
		}

		.label {
			padding-top: 0;
		}
	}
</style>
