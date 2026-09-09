<script lang="ts">
	import { onMount, untrack } from 'svelte';
	import { deserialize } from '$app/forms';
	import HoverToken from '$lib/HoverToken.svelte';
	import ExitControl from '$lib/ExitControl.svelte';
	import AudioContextPlayer from '$lib/AudioContextPlayer.svelte';
	import MorphologyChip from '$lib/MorphologyChip.svelte';
	import PosChip from '$lib/PosChip.svelte';
	import StrengthChip from '$lib/StrengthChip.svelte';
	import StudySettings from '$lib/StudySettings.svelte';
	import { m } from '$lib/paraglide/messages.js';
	import { readReturnTo } from '$lib/returnTo';
	import { getLocale } from '$lib/paraglide/runtime.js';
	import { buildSegments } from '$lib/segments';
	import { statusColorVar } from '$lib/wordLabels';
	import {
		CheckResult,
		ReviewMode,
		type ProductionAttempt,
		type ReviewCard,
		type UserWord
	} from '$lib/gen/vocab/v1/vocab_pb';
	import type { Text, Token } from '$lib/gen/text/v1/text_pb';
	import type { PageData } from './$types';

	let { data }: { data: PageData } = $props();

	// Exit goes back to whatever the study panel recorded on the way in, so a
	// session launched from /?id=<text> returns to that text rather than the
	// default one. SSR has no sessionStorage, so this starts at '/' and is
	// corrected on hydration.
	let returnHref = $state('/');
	onMount(() => {
		returnHref = readReturnTo();
	});

	type Outcome = 'pending' | 'completed' | 'correct' | 'wrong';
	type TierMove = { lemma: string; from: string; to: string; nextReviewAt: string };
	type TierTransition = { from: string; to: string };
	type MasteryTransition = { from: number; to: number };
	type PassageView = { content: string; tokens: Token[] };

	// The streak meter is a shape, not a counter -- past a handful of bars it
	// stops reading as a rising run and starts reading as a chart.
	const STREAK_METER_MAX_BARS = 6;

	// The fixed roster for this session -- the progress arc is computed
	// against this, never against `queue` (which shrinks as cards are
	// answered). Re-seeded only when the due-set itself changes (a genuinely
	// new session/load()).
	let lastLoadedIds = untrack(() => data.cards.map((c) => `${c.id}:${c.completed}`).join(','));
	let originalCards = $state<ReviewCard[]>(untrack(() => [...data.cards]));
	let queue = $state<ReviewCard[]>(untrack(() => data.cards.filter((card) => !card.completed)));
	let outcomes = $state<Outcome[]>(
		untrack(() => data.cards.map((card) => (card.completed ? 'completed' : 'pending')))
	);
	let combo = $state(0);
	let correctCount = $state(0);
	let latencies = $state<number[]>([]);
	let sourceTextIds = $state<string[]>([]);
	let recapTierTransitions = $state<Record<string, TierTransition>>({});
	let recapMasteryTransitions = $state<Record<string, MasteryTransition>>({});
	let dueCount = $state<number | null>(null);
	let dueCountStatus = $state<'idle' | 'loading' | 'loaded' | 'error'>('idle');
	let productionResult = $state<ProductionAttempt | null>(null);
	let productionPolling = $state(false);
	let productionPollStarted = $state(false);

	$effect(() => {
		const incomingIds = data.cards.map((c) => `${c.id}:${c.completed}`).join(',');
		if (incomingIds === lastLoadedIds) return;
		lastLoadedIds = incomingIds;

		originalCards = [...data.cards];
		queue = data.cards.filter((reviewCard) => !reviewCard.completed);
		outcomes = data.cards.map((reviewCard) => (reviewCard.completed ? 'completed' : 'pending'));
		combo = 0;
		correctCount = 0;
		latencies = [];
		sourceTextIds = [];
		recapTierTransitions = {};
		recapMasteryTransitions = {};
		dueCount = null;
		dueCountStatus = 'idle';
		productionResult = null;
		productionPolling = false;
		productionPollStarted = false;
	});

	let answer = $state('');
	let attempt = $state('');
	let isRetry = $state(false);
	let feedback = $state<'close' | 'wrong' | null>(null);
	let correctAnswer = $state('');
	let tierMove = $state<TierMove | null>(null);
	let submitting = $state(false);
	let errorMessage = $state('');
	let shownAt = $state(Date.now());
	let inputEl: HTMLInputElement | HTMLTextAreaElement | undefined = $state();
	let reviewText = $state<Text | null>(null);
	let reviewTokenPosition = $state<number | null>(null);
	let savedSenses = $state<Record<string, string>>({});

	const total = $derived(originalCards.length);
	const currentIndex = $derived(total - queue.length);
	const card = $derived(queue[0] ?? null);
	const context = $derived(card?.context ?? null);
	const productionCard = $derived(
		originalCards.find((item) => item.mode === ReviewMode.PRODUCTION) ?? null
	);
	const currentSection = $derived(card?.section ?? 'transfer');
	const sectionCards = $derived(originalCards.filter((item) => item.section === currentSection));
	const sectionPosition = $derived.by(() => {
		if (!card) return 0;
		const position = sectionCards.findIndex((item) => item.id === card.id);
		return position < 0 ? 0 : position + 1;
	});
	$effect(() => {
		if (
			productionCard?.completed &&
			productionCard.productionAttemptId &&
			!productionResult &&
			!productionPollStarted
		) {
			void pollProduction(productionCard.productionAttemptId);
		}
	});
	const done = $derived(feedback === 'wrong' || (feedback === null && correctAnswer !== ''));
	const sessionFinished = $derived(total > 0 && queue.length === 0);
	// A resumed session knows that earlier items were completed, but not their
	// result. Keep this visit's accuracy honest rather than counting those as
	// misses through a zero numerator.
	const answeredCount = $derived(
		outcomes.filter((outcome) => outcome === 'correct' || outcome === 'wrong').length
	);
	const reviewedWords = $derived.by(() => {
		const seen = new Set<string>();
		return originalCards.flatMap((reviewCard) => {
			const word = reviewCard.word;
			const key = word?.id || word?.lemma;
			if (!word || !key || seen.has(key)) return [];
			seen.add(key);
			return [word];
		});
	});

	const dateFormatter = $derived(new Intl.DateTimeFormat(getLocale(), { day: 'numeric', month: 'short' }));
	const relativeFormatter = $derived(
		new Intl.RelativeTimeFormat(getLocale(), { numeric: 'always' })
	);

	// Largest unit first, so "in 4 days" beats "in 96 hours".
	const RELATIVE_UNITS: [Intl.RelativeTimeFormatUnit, number][] = [
		['year', 365 * 24 * 60 * 60 * 1000],
		['month', 30 * 24 * 60 * 60 * 1000],
		['day', 24 * 60 * 60 * 1000],
		['hour', 60 * 60 * 1000],
		['minute', 60 * 1000]
	];

	function formatRelative(rfc3339: string): string {
		const target = new Date(rfc3339).getTime();
		if (!Number.isFinite(target)) return '';
		const delta = target - Date.now();
		for (const [unit, ms] of RELATIVE_UNITS) {
			if (Math.abs(delta) >= ms) return relativeFormatter.format(Math.round(delta / ms), unit);
		}
		return relativeFormatter.format(Math.round(delta / 60_000), 'minute');
	}

	function formatSavedOn(rfc3339: string): string {
		const saved = new Date(rfc3339);
		return Number.isFinite(saved.getTime()) ? dateFormatter.format(saved) : '';
	}

	// The passage to render once the answer is in. Its bounds come from the
	// card's context when there is one, so the post-answer render re-slices
	// exactly the window that was on screen a moment ago and the brighten
	// reads as one continuous element rather than a re-layout. Context-free
	// modes have no such window, so their sentence is found here instead.
	const passageView = $derived.by((): PassageView | null => {
		if (!reviewText || reviewTokenPosition === null) return null;

		let start = context?.passageStart ?? 0;
		let end = context?.passageEnd ?? 0;
		if (end <= start) {
			const bounds = sentenceBounds(reviewText, reviewTokenPosition);
			if (!bounds) return null;
			[start, end] = bounds;
		}

		const tokens = reviewText.tokens
			.filter((token) => token.start >= start && token.end <= end)
			.map((token) => ({ ...token, start: token.start - start, end: token.end - start }));
		if (tokens.length === 0) return null;

		return { content: reviewText.content.slice(start, end), tokens };
	});

	// Mirrors internal/vocab/snippet.go's boundary rule.
	function sentenceBounds(text: Text, position: number): [number, number] | null {
		const target = text.tokens.find((token) => token.position === position);
		if (!target) return null;

		const boundaries = '.!?\n';
		let start = target.start;
		while (start > 0 && !boundaries.includes(text.content[start - 1])) start -= 1;

		let end = target.end;
		while (end < text.content.length && !boundaries.includes(text.content[end])) end += 1;
		if (end < text.content.length) end += 1;

		return [start, end];
	}

	const passageSegments = $derived(
		passageView ? buildSegments(passageView.content, passageView.tokens) : []
	);
	const accuracy = $derived(
		answeredCount > 0 ? Math.round((correctCount / answeredCount) * 100) : null
	);

	// Median, not mean: one card left open while the learner walks away
	// would otherwise define the whole session's pace.
	const paceSeconds = $derived.by(() => {
		if (latencies.length === 0) return null;
		const sorted = [...latencies].sort((a, b) => a - b);
		const middle = Math.floor(sorted.length / 2);
		const median =
			sorted.length % 2 === 0 ? (sorted[middle - 1] + sorted[middle]) / 2 : sorted[middle];
		return Math.max(1, Math.round(median / 1000));
	});

	const streakBars = $derived(
		Array.from({ length: Math.min(combo, STREAK_METER_MAX_BARS) }, (_, i) => 6 + i * 3)
	);

	$effect(() => {
		if (card && !done) inputEl?.focus();
	});

	const statusLabels: Record<string, () => string> = {
		new: m.practiceStatusNew,
		learning: m.practiceStatusLearning,
		familiar: m.practiceStatusFamiliar,
		strong: m.practiceStatusStrong,
		known: m.practiceStatusKnown
	};

	function statusText(status: string | undefined) {
		return statusLabels[status ?? '']?.() ?? status ?? '';
	}

	function masteryPercent(score: number): number {
		if (!Number.isFinite(score)) return 0;
		return Math.round(Math.min(1, Math.max(0, score)) * 100);
	}

	function resetForNextCard() {
		answer = '';
		attempt = '';
		isRetry = false;
		feedback = null;
		correctAnswer = '';
		tierMove = null;
		errorMessage = '';
		reviewText = null;
		reviewTokenPosition = null;
		savedSenses = {};
		shownAt = Date.now();
	}

	async function loadDueCount() {
		if (dueCountStatus === 'loading' || dueCountStatus === 'loaded') return;
		dueCountStatus = 'loading';
		try {
			const response = await fetch('?/getDueCount', {
				method: 'POST',
				body: new URLSearchParams()
			});
			const result = deserialize(await response.text());
			if (result.type !== 'success') throw new Error('due count failed');

			const count = (result.data as { dueCount?: number }).dueCount;
			if (typeof count !== 'number') throw new Error('due count missing');
			dueCount = count;
			dueCountStatus = 'loaded';
		} catch {
			dueCountStatus = 'error';
		}
	}

	async function pollProduction(attemptId: string) {
		if (productionPolling || attemptId === '') return;
		productionPolling = true;
		productionPollStarted = true;
		try {
			for (let i = 0; i < 30; i += 1) {
				const formData = new FormData();
				formData.set('productionAttemptId', attemptId);
				const response = await fetch('?/getProductionAttempt', { method: 'POST', body: formData });
				const result = deserialize(await response.text());
				if (result.type !== 'success') return;
				const attempt = (result.data as { attempt?: ProductionAttempt }).attempt;
				if (!attempt) return;
				productionResult = attempt;
				if (attempt.status === 'graded' || attempt.status === 'failed' || attempt.status === 'skipped') {
					return;
				}
				await new Promise((resolve) => setTimeout(resolve, 2000));
			}
		} finally {
			productionPolling = false;
		}
	}

	async function submitProduction(skipped = false) {
		if (!card || card.mode !== ReviewMode.PRODUCTION || submitting || (!skipped && answer.trim() === '')) {
			return;
		}
		submitting = true;
		errorMessage = '';
		const attemptId = card.productionAttemptId;
		const formData = new FormData();
		formData.set('productionAttemptId', attemptId);
		formData.set('practiceSessionItemId', card.practiceSessionItemId);
		formData.set('answer', skipped ? '' : answer.trim());
		formData.set('feedbackLanguage', getLocale());
		formData.set('skipped', String(skipped));
		try {
			const response = await fetch('?/submitProduction', { method: 'POST', body: formData });
			const result = deserialize(await response.text());
			if (result.type !== 'success') throw new Error('submit production failed');
			const attempt = (result.data as { attempt?: ProductionAttempt }).attempt;
			if (attempt) productionResult = attempt;
			outcomes[currentIndex] = 'completed';
			const endingSession = queue.length === 1;
			queue = queue.slice(1);
			resetForNextCard();
			if (endingSession) void loadDueCount();
			if (!skipped && attemptId) {
				void pollProduction(attemptId);
			}
		} catch {
			errorMessage = m.practiceErrorGeneric();
		} finally {
			submitting = false;
		}
	}

	function advance() {
		const endingSession = queue.length === 1;
		queue = queue.slice(1);
		resetForNextCard();
		if (endingSession) void loadDueCount();
	}

	function startAnotherSession() {
		window.location.reload();
	}

	function isInteractiveTarget(target: EventTarget | null) {
		const interactive =
			target instanceof HTMLElement
				? target.closest('button, a, input, textarea, select, [contenteditable="true"], [role="button"]')
				: null;
		return !!interactive && !(interactive instanceof HTMLButtonElement && interactive.disabled);
	}

	function isTextEntryTarget(target: EventTarget | null) {
		return (
			target instanceof HTMLElement &&
			!!target.closest('input, textarea, [contenteditable="true"]')
		);
	}

	function handleKeydown(event: KeyboardEvent) {
		if (submitting) return;

		const isGiveUpShortcut =
			event.key === 'Enter' && (event.ctrlKey || event.metaKey) && !event.altKey;
		if (isGiveUpShortcut && card?.mode === ReviewMode.PRODUCTION && !done) {
			event.preventDefault();
			void submitProduction();
			return;
		}
		const isActionTarget =
			event.target instanceof HTMLElement &&
			!!event.target.closest('button, a, select, [role="button"]');
		if (isGiveUpShortcut && card && !done && !isActionTarget) {
			event.preventDefault();
			submit(true);
			return;
		}

		if (isTextEntryTarget(event.target)) return;

		// The theme/language popovers live in this screen's bottom panel, so a
		// digit pressed while one is open must not double as a card answer.
		if (event.target instanceof HTMLElement && event.target.closest('.footer')) return;

		const optionIndex = Number(event.key) - 1;
		if (
			card?.mode === ReviewMode.RECOGNITION &&
			!done &&
			optionIndex >= 0 &&
			optionIndex < card.options.length &&
			!event.ctrlKey &&
			!event.metaKey &&
			!event.altKey
		) {
			const option = card.options[optionIndex];
			if (option !== undefined) {
				event.preventDefault();
				selectOption(option);
			}
			return;
		}

		if (event.key === 'Enter' && done && !isInteractiveTarget(event.target)) {
			event.preventDefault();
			advance();
		}
	}

	function selectOption(option: string) {
		if (done || submitting) return;
		answer = option;
		submit();
	}

	async function submit(giveUp = false) {
		if (!card || submitting || (!giveUp && answer.trim() === '')) return;
		submitting = true;
		errorMessage = '';

		const latencyMs = Date.now() - shownAt;
		const formData = new FormData();
		formData.set('userWordId', card.word?.id ?? '');
		formData.set('reviewCardId', card.id ?? '');
		formData.set('practiceSessionItemId', card.practiceSessionItemId);
		formData.set('answer', giveUp ? '' : answer);
		formData.set('isRetry', String(giveUp ? true : isRetry));
		formData.set('latencyMs', String(latencyMs));
		formData.set('wordContextId', card.wordContextId);
		formData.set('mode', String(card.mode));

		try {
			const response = await fetch('?/submitAnswer', { method: 'POST', body: formData });
			const result = deserialize(await response.text());
			if (result.type !== 'success') {
				throw new Error('submit failed');
			}

			const {
				result: checkResult,
				correctAnswer: revealed,
				word: updatedWord,
				contextText,
				contextTokenPosition,
				savedSenses: returnedSavedSenses
			} = result.data as {
				result: CheckResult;
				correctAnswer?: string;
				word?: UserWord;
				contextText?: Text;
				contextTokenPosition?: number;
				savedSenses?: Record<string, string>;
			};

			if (checkResult === CheckResult.CLOSE && !isRetry && !giveUp) {
				feedback = 'close';
				answer = '';
				isRetry = true;
				inputEl?.focus();
				return;
			}

			// The recap starts from the original card roster, but a terminal
			// answer returns the word with its newly scheduled review time and
			// recalculated mastery. Keep that roster snapshot current so the
			// recap agrees with the outcome message above it.
			if (updatedWord?.id) {
				const reviewedWordId = card.word?.id ?? updatedWord.id;
				const previousMastery = recapMasteryTransitions[reviewedWordId]?.from ?? card.word?.masteryScore ?? 0;
				originalCards = originalCards.map((reviewCard) =>
					reviewCard.word?.id === reviewedWordId
						? { ...reviewCard, word: updatedWord }
						: reviewCard
				);
				recapTierTransitions = {
					...recapTierTransitions,
					[reviewedWordId]: {
						from: card.word?.status ?? '',
						to: updatedWord.status
					}
				};
				recapMasteryTransitions = {
					...recapMasteryTransitions,
					[reviewedWordId]: { from: previousMastery, to: updatedWord.masteryScore }
				};
			}

			if (checkResult === CheckResult.EXACT && !giveUp) {
				feedback = null;
				correctAnswer = answer; // non-empty sentinel so `done` flips true
				outcomes[currentIndex] = 'correct';
				combo += 1;
				correctCount += 1;
			} else {
				feedback = 'wrong';
				attempt = giveUp ? '' : answer.trim();
				correctAnswer = revealed ?? '';
				outcomes[currentIndex] = 'wrong';
				combo = 0;
			}

			latencies = [...latencies, latencyMs];
			const textId = card.context?.textId ?? '';
			if (textId !== '' && !sourceTextIds.includes(textId)) {
				sourceTextIds = [...sourceTextIds, textId];
			}

			if (card.word?.lemma) {
				tierMove = {
					lemma: card.word.lemma,
					from: card.word.status ?? '',
					to: updatedWord?.status ?? card.word.status ?? '',
					nextReviewAt: updatedWord?.nextReviewAt ?? ''
				};
			}

			reviewText = contextText ?? null;
			reviewTokenPosition = contextText ? (contextTokenPosition ?? null) : null;
			savedSenses = { ...(returnedSavedSenses ?? {}) };
		} catch {
			errorMessage = m.practiceErrorGeneric();
		} finally {
			submitting = false;
		}
	}
</script>

<svelte:window onkeydown={handleKeydown} />

<svelte:head>
	<title>{m.practiceEyebrow()}</title>
</svelte:head>

<div class="screen">
	<header>
		<span class="eyebrow">{m.practiceEyebrow()}</span>
		{#if total > 0}
			<div
				class="arc"
				role="progressbar"
				aria-valuenow={Math.min(currentIndex + 1, total)}
				aria-valuemax={total}
				aria-label={m.practiceProgressLabel({
					current: Math.min(currentIndex + 1, total),
					total
				})}
			>
				{#each outcomes as outcome, i (i)}
					<span
						class="segment"
						class:correct={outcome === 'correct'}
						class:completed={outcome === 'completed'}
						class:wrong={outcome === 'wrong'}
						class:current={i === currentIndex}
					></span>
				{/each}
			</div>
			<span class="counter">{Math.min(currentIndex + 1, total)} / {total}</span>
		{:else}
			<span class="arc-spacer"></span>
		{/if}
		<div class="header-controls">
			<ExitControl href={returnHref} label={m.exitPracticeLabel()} />
		</div>
	</header>

	<div class="stage">
		{#if total === 0}
			<p class="quiet">{m.practiceEmptyState()}</p>
		{:else if sessionFinished}
			<section class="recap" aria-labelledby="practice-recap-title">
				<p class="recap-kicker">{m.practiceRecapEyebrow()}</p>
				<h1 id="practice-recap-title" class="recap-title">{m.practiceRecapTitle()}</h1>
				<p class="recap-summary">
					{m.practiceRecapKeptActive({ count: reviewedWords.length })}
					{#if data.anchorTitle}
						<span>{m.practiceRecapSource({ title: data.anchorTitle })}</span>
					{/if}
				</p>
				{#if productionCard && productionResult?.status !== 'skipped'}
					<div class="production-result" aria-live="polite">
						{#if productionResult?.status === 'graded'}
							<div class="production-score">
								<span>{m.practiceProductionResultLabel()}</span>
								<strong>{productionResult.totalPoints} / 5</strong>
							</div>
							<p>{productionResult.feedback}</p>
							<div class="production-bonuses">
								{#if productionResult.taskFulfilled}<span>{m.practiceProductionTaskMet()}</span>{/if}
								{#if productionResult.detailBonus}<span>{m.practiceProductionDetailBonus()}</span>{/if}
								{#if productionResult.ambitionBonus}<span>{m.practiceProductionAmbitionBonus()}</span>{/if}
							</div>
							{#if productionResult.correction}
								<div class="production-correction">
									<span>{m.practiceProductionCorrection()}</span>
									<p>{productionResult.correction}</p>
								</div>
							{/if}
						{:else if productionResult?.status === 'failed'}
							<p>{m.practiceProductionFailed()}</p>
						{:else}
							<p>{m.practiceProductionPending()}</p>
							<button
								type="button"
								class="production-check"
								disabled={productionPolling}
								onclick={() => pollProduction(productionCard.productionAttemptId)}
							>
								{productionPolling
									? m.practiceProductionChecking()
									: m.practiceProductionCheckAgain()}
							</button>
						{/if}
					</div>
				{/if}
				<div class="reviewed-vocabulary" aria-label={m.vocabLabel()}>
					<div class="reviewed-words">
					{#each reviewedWords as word (word.id || word.lemma)}
						{@const transition = recapTierTransitions[word.id]}
						{@const masteryTransition = recapMasteryTransitions[word.id]}
						{@const previousMastery = masteryPercent(masteryTransition?.from ?? word.masteryScore)}
						{@const currentMastery = masteryPercent(masteryTransition?.to ?? word.masteryScore)}
						{@const masteryDeltaStart = Math.min(previousMastery, currentMastery)}
						{@const masteryDeltaWidth = Math.abs(currentMastery - previousMastery)}
						<a
								class="reviewed-word"
								href={`/vocab/${encodeURIComponent(word.id)}`}
								style={`--tier-color: var(${statusColorVar(word.status)})`}
							>
								<span class="reviewed-lemma">{word.lemma}</span>
								{#if word.translation}
									<span class="reviewed-translation">{word.translation}</span>
								{/if}
								<div class="progress-stack">
									<div class="progress-row">
										<span class="progress-label">{m.vocabMasteryLabel()}</span>
										<span
											class="progress-track mastery-track"
											role="progressbar"
											aria-valuenow={currentMastery}
											aria-valuemin="0"
											aria-valuemax="100"
											aria-label={`${m.vocabMasteryLabel()} ${previousMastery}% → ${currentMastery}%`}
										>
											<span class="mastery-baseline" style={`width: ${previousMastery}%`}></span>
											{#if masteryDeltaWidth > 0}
												<span
													class="mastery-delta"
													class:declined={currentMastery < previousMastery}
													style={`left: ${masteryDeltaStart}%; width: ${masteryDeltaWidth}%`}
												></span>
											{/if}
										</span>
										<span class="progress-value">{currentMastery}%</span>
									</div>
								</div>
								<span class="reviewed-next" class:unscheduled={word.nextReviewAt === ''}>
									{#if word.nextReviewAt === ''}
										{m.vocabNotScheduledLabel()}
									{:else}
										{m.vocabNextReviewShort({ date: formatRelative(word.nextReviewAt) })}
									{/if}
								</span>
								<span class="reviewed-chips">
									{#if word.pos}<PosChip pos={word.pos} />{/if}
									{#if word.status}
										{#if transition?.from && transition.to && transition.from !== transition.to}
											<span
												class="tier-transition"
												aria-label={`${statusText(transition.from)} → ${statusText(transition.to)}`}
											>
												<StrengthChip
													status={transition.from}
													label={statusText(transition.from)}
												/>
												<span class="tier-arrow" aria-hidden="true">→</span>
												<StrengthChip
													status={transition.to}
													label={statusText(transition.to)}
												/>
											</span>
										{:else}
											<StrengthChip status={word.status} label={statusText(word.status)} />
										{/if}
									{/if}
								</span>
							</a>
						{/each}
					</div>
				</div>

				<div class="recap-actions">
					{#if dueCount !== 0}
						<button
							type="button"
							class="button primary"
							onclick={startAnotherSession}
							aria-busy={dueCountStatus === 'loading'}
						>
							{m.practiceRecapAgainButton()}
							{#if dueCountStatus === 'loading'}
								<span class="badge pending" aria-hidden="true">…</span>
							{:else if dueCount !== null && dueCount > 0}
								<span class="badge">{dueCount > 99 ? '99+' : dueCount}</span>
							{/if}
						</button>
					{/if}
					<a href={returnHref} class="button ghost recap-exit">{m.practiceRecapQuitButton()}</a>
				</div>
			</section>
		{:else if card}
			<form
				class="column"
				onsubmit={(e) => {
					e.preventDefault();
					if (card.mode === ReviewMode.PRODUCTION) {
						submitProduction();
					} else if (done) {
						advance();
					} else {
						submit();
					}
				}}
			>
				<div class="section-heading">
					<span class="section-name">
						{#if currentSection === 'warmup'}
							{m.practiceSectionWarmup()}
						{:else if currentSection === 'focus' && data.anchorTitle}
							{m.practiceSectionFocus({ title: data.anchorTitle })}
						{:else if currentSection === 'production'}
							{m.practiceSectionProduction()}
						{:else}
							{m.practiceSectionTransfer()}
						{/if}
					</span>
					<span class="section-count">{sectionPosition} / {sectionCards.length}</span>
				</div>
				{#if context && card.mode === ReviewMode.RECALL}
					<p class="source">
						<span class="source-label">{m.practiceSourceLabel()}</span>
						<a class="source-title" href={`/?id=${context.textId}`}>{context.title}</a>
						{#if context.savedAt}
							<span class="source-saved">
								{m.practiceSavedOn({ date: formatSavedOn(context.savedAt) })}
							</span>
						{/if}
					</p>
				{/if}

				{#if card.mode === ReviewMode.PRODUCTION}
					<div class="production-prompt">
						<p class="prompt-label">{m.practiceProductionPrompt()}</p>
						<p class="prompt-lemma">{card.word?.lemma}</p>
						{#if card.promptTranslation}
							<p class="production-translation">{card.promptTranslation}</p>
						{/if}
						<p class="production-guidance">{m.practiceProductionGuidance()}</p>
						<p class="production-stretch">{m.practiceProductionStretch()}</p>
					</div>
					<textarea
						class="production-answer"
						bind:this={inputEl}
						bind:value={answer}
						rows="4"
						maxlength="1000"
						aria-label={m.practiceProductionAnswerLabel()}
						placeholder={m.practiceProductionPlaceholder()}
						autocomplete="off"
						spellcheck="false"
						disabled={submitting}
					></textarea>
				{:else if card.mode === ReviewMode.RECOGNITION}
					<p class="prompt-lemma">{card.word?.lemma}</p>
					<div class="options" role="group" aria-label={m.practiceRecognitionPrompt()}>
						{#each card.options as option, i (i)}
							<button
								type="button"
								class="option"
								aria-keyshortcuts={String(i + 1)}
								class:correct-option={done && option === correctAnswer}
								class:wrong-option={done && feedback === 'wrong' && option === answer}
								disabled={submitting || done}
								onclick={() => selectOption(option)}
							>
								<span class="option-key" aria-hidden="true">{i + 1}</span>
								{option}
							</button>
						{/each}
					</div>
				{:else if card.mode === ReviewMode.TYPED_RECOGNITION}
					<p class="prompt-label">{m.practiceTypedRecognitionPrompt()}</p>
					<p class="prompt-lemma">{card.promptTranslation}</p>
					<p class="passage centered" class:answered={done}>
						<span class="blank" class:filled={done} class:wrong={feedback === 'wrong'}>
							{#if done}{correctAnswer}{:else}<input
									bind:this={inputEl}
									bind:value={answer}
									type="text"
									aria-label={m.practiceTypedAnswerLabel()}
									autocomplete="off"
									autocapitalize="off"
									spellcheck="false"
									disabled={submitting}
								/>{/if}
						</span>
					</p>
				{:else}
					<p class="passage" class:answered={done}>
						{#if done && passageSegments.length > 0}
							{#each passageSegments as segment, i (i)}{#if segment.type === 'token'}<span
										class="review-token"
										class:review-target={segment.token.position === reviewTokenPosition}
										class:wrong-target={feedback === 'wrong' &&
											segment.token.position === reviewTokenPosition}
										><HoverToken
											token={segment.token}
											textId={reviewText?.id ?? ''}
											{savedSenses}
										/></span
									>{:else}{segment.text}{/if}{/each}
						{:else}<span class="dim">{context?.leadIn ?? ''}</span><span class="focus"
								>{card.snippetBefore}<span
									class="blank"
									class:filled={done}
									class:wrong={feedback === 'wrong'}
									>{#if done}{correctAnswer}{:else}<input
											bind:this={inputEl}
											bind:value={answer}
											type="text"
											aria-label={m.practiceBlankLabel()}
											autocomplete="off"
											autocapitalize="off"
											spellcheck="false"
											disabled={submitting}
										/>{/if}</span
								>{card.snippetAfter}</span
							><span class="dim">{context?.leadOut ?? ''}</span>
						{/if}
					</p>
				{/if}

				{#if card.word?.status || card.word?.pos || ((!done && context?.tense) || (!done && context?.person))}
					<p class="grammar">
						{#if card.word?.status}
							<StrengthChip
								status={card.word.status}
								label={statusText(card.word.status)}
							/>
						{/if}
						{#if card.word?.pos}
							<PosChip pos={card.word.pos} />
						{/if}
						{#if !done && context?.tense}
							<MorphologyChip category="tense" code={context.tense} />
						{/if}
						{#if !done && context?.person}
							<MorphologyChip category="person" code={context.person} />
						{/if}
					</p>
				{/if}

				{#if done && context && card.mode === ReviewMode.RECALL}
					<div class="audio-context">
						<AudioContextPlayer
							textId={context.textId}
							tokenStart={context.audioStartToken}
							tokenEnd={context.audioEndToken}
						/>
					</div>
				{/if}

				{#if feedback === 'close'}
					<p class="hint">{m.practiceCloseRetry()}</p>
				{/if}

				{#if errorMessage}
					<p class="hint error">{errorMessage}</p>
				{/if}

				{#if card.mode === ReviewMode.PRODUCTION}
					<div class="actions production-actions">
						<button
							type="submit"
							class="button primary"
							disabled={submitting || answer.trim() === ''}
						>
							{submitting ? m.practiceProductionSubmitting() : m.practiceProductionSubmit()}
						</button>
						<button
							type="button"
							class="button ghost"
							disabled={submitting}
							onclick={() => submitProduction(true)}
						>
							{m.practiceProductionSkip()}
						</button>
						<span class="key-hint">{m.practiceProductionKeyHint()}</span>
					</div>
				{:else if done}
					<div class="outcome">
						<span class="outcome-pill" class:missed={feedback === 'wrong'}>
							{#if feedback === 'wrong'}
								{m.practiceMissedPill()}
							{:else if combo > 1}
								{m.practiceCorrectPill({ count: combo })}
							{:else}
								{m.practiceCorrectPillFirst()}
							{/if}
						</span>
						{#if feedback === 'wrong' && attempt !== ''}
							<span class="attempt">{attempt}</span>
						{/if}
						{#if tierMove && tierMove.nextReviewAt}
							<span class="outcome-note">
								{#if tierMove.to !== tierMove.from}
									{m.practiceTierMove({
										lemma: tierMove.lemma,
										tier: statusText(tierMove.to),
										when: formatRelative(tierMove.nextReviewAt)
									})}
								{:else}
									{m.practiceTierSame({
										lemma: tierMove.lemma,
										when: formatRelative(tierMove.nextReviewAt)
									})}
								{/if}
							</span>
						{/if}
						<button type="submit" class="button primary next">{m.practiceNextButton()}</button>
					</div>
				{:else}
					<div class="actions">
						{#if card.mode !== ReviewMode.RECOGNITION}
							<button
								type="submit"
								class="button primary"
								disabled={submitting || answer.trim() === ''}
							>
								{m.practiceCheckButton()}
							</button>
						{/if}
						<button type="button" class="button ghost" disabled={submitting} onclick={() => submit(true)}>
							{m.practiceGiveUpButton()}
						</button>
						<span class="key-hint">{m.practiceKeyHint()}</span>
					</div>
				{/if}
			</form>
		{/if}
	</div>

	{#if total > 0 && !sessionFinished}
		<footer class="session-footer">
			<div class="session-stats">
				<span class="stat streak">
					<span class="stat-label">{m.practiceStreakLabel()}</span>
					<span class="streak-count">{combo}</span>
					<span class="meter" aria-hidden="true">
						{#each streakBars as height, i (i)}
							<span
								class="bar"
								class:newest={i === streakBars.length - 1}
								style={`height: ${height}px`}
							></span>
						{/each}
					</span>
				</span>
				<span class="stat">
					{m.practiceAccuracyLabel()}
					<span class="stat-value">{accuracy === null ? '—' : `${accuracy}%`}</span>
				</span>
				<span class="stat">
					{m.practicePaceLabel()}
					<span class="stat-value">
						{paceSeconds === null ? '—' : m.practicePaceValue({ seconds: paceSeconds })}
					</span>
				</span>
				<span class="stat">
					{m.practicePassagesLabel()}
					<span class="stat-value">{sourceTextIds.length}</span>
				</span>
			</div>
			<div class="practice-settings"><StudySettings hasAccount={data.hasAccount} /></div>
		</footer>
	{/if}
</div>

<style>
	/* Every color here is a theme variable or a mix of two -- the design's
	   hex values only existed because its HTML prototype couldn't read
	   app.css. --dim is de-emphasised interface text; --rule is the hairline
	   shared by the footer border and the empty arc. */
	.screen {
		--dim: color-mix(in srgb, var(--sub-color) 35%, var(--text-color));
		--rule: color-mix(in srgb, var(--sub-color) 25%, var(--bg-color));

		display: flex;
		flex-direction: column;
		min-height: 100vh;
		background: var(--bg-color);
	}

	header {
		display: flex;
		align-items: center;
		gap: 20px;
		padding: 20px 44px 16px;
	}

	.eyebrow {
		font-family: var(--font-mono);
		font-size: 10.5px;
		letter-spacing: 0.14em;
		text-transform: uppercase;
		color: var(--sub-color);
	}

	/* The arc is the session's shape: one segment per card on the roster,
	   the current one widened and lit. It's the only glow in the design. */
	.arc,
	.arc-spacer {
		flex: 1;
		display: flex;
		align-items: center;
		gap: 3px;
		min-width: 0;
	}

	.segment {
		flex: 1;
		height: 2px;
		background: var(--rule);
		transition: flex-grow 220ms ease;
	}

	.segment.correct {
		background: var(--main-color);
	}

	.segment.completed {
		background: color-mix(in srgb, var(--main-color) 55%, var(--rule));
	}

	.segment.wrong {
		background: var(--error-color);
	}

	.segment.current {
		flex: 2.4;
		background: var(--main-color);
		box-shadow: 0 0 8px color-mix(in srgb, var(--main-color) 80%, transparent);
	}

	.counter {
		font-family: var(--font-mono);
		font-size: 10.5px;
		color: var(--sub-color);
	}

	/* The study settings footer owns theme and language on this full-screen
	   route. The header keeps a single, unambiguous way out of practice. */
	.header-controls {
		display: flex;
		align-items: center;
	}

	.stage {
		flex: 1;
		display: flex;
		flex-direction: column;
		justify-content: center;
		align-items: center;
		padding: 0 44px;
		min-height: 0;
	}

	.column {
		width: 100%;
		max-width: 760px;
		display: flex;
		flex-direction: column;
		gap: 26px;
	}

	.section-heading {
		display: flex;
		align-items: baseline;
		justify-content: space-between;
		gap: 16px;
		padding-bottom: 10px;
		border-bottom: 1px solid var(--rule);
		font-family: var(--font-mono);
		font-size: 10px;
		letter-spacing: 0.12em;
		text-transform: uppercase;
	}

	.section-name {
		min-width: 0;
		overflow: hidden;
		color: var(--main-color);
		text-overflow: ellipsis;
		white-space: nowrap;
	}

	.section-count {
		color: var(--sub-color);
	}

	.quiet {
		margin: 0;
		font-family: var(--font-display);
		font-style: italic;
		color: var(--sub-color);
	}

	.recap {
		width: 100%;
		max-width: 680px;
		display: flex;
		flex-direction: column;
		align-items: center;
		gap: 18px;
		padding: 44px 48px;
		border: 1px solid var(--rule);
		background: color-mix(in srgb, var(--sub-alt-color) 42%, var(--bg-color));
		text-align: center;
	}

	.recap-kicker {
		margin: 0;
		font-family: var(--font-mono);
		font-size: 10px;
		letter-spacing: 0.14em;
		text-transform: uppercase;
		color: var(--main-color);
	}

	.recap-title {
		margin: 0;
		font-family: var(--font-display);
		font-size: clamp(30px, 5vw, 46px);
		font-weight: 400;
		letter-spacing: -0.025em;
		color: var(--text-color);
	}

	.recap-summary {
		display: flex;
		flex-direction: column;
		gap: 4px;
		margin: 0;
		color: var(--sub-color);
		font-size: 13px;
	}

	.production-result {
		width: 100%;
		box-sizing: border-box;
		padding: 16px 18px;
		border: 1px solid color-mix(in srgb, var(--main-color) 45%, var(--rule));
		background: color-mix(in srgb, var(--main-color) 5%, transparent);
		text-align: left;
	}

	.production-result p {
		margin: 8px 0 0;
		line-height: 1.5;
	}

	.production-check {
		margin-top: 12px;
		padding: 0;
		border: 0;
		border-bottom: 1px solid currentColor;
		font: 11px var(--font-mono);
		color: var(--main-color);
		background: transparent;
		cursor: pointer;
	}

	.production-check:disabled {
		opacity: 0.6;
		cursor: wait;
	}

	.production-score {
		display: flex;
		align-items: baseline;
		justify-content: space-between;
		font-family: var(--font-mono);
		font-size: 10px;
		letter-spacing: 0.1em;
		text-transform: uppercase;
		color: var(--sub-color);
	}

	.production-score strong {
		font-size: 15px;
		color: var(--main-color);
	}

	.production-bonuses {
		display: flex;
		gap: 6px;
		flex-wrap: wrap;
		margin-top: 12px;
	}

	.production-bonuses span {
		padding: 3px 8px;
		border: 1px solid var(--rule);
		border-radius: 999px;
		font-family: var(--font-mono);
		font-size: 9px;
		color: var(--main-color);
	}

	.production-correction {
		margin-top: 14px;
		padding-top: 12px;
		border-top: 1px solid var(--rule);
	}

	.production-correction > span {
		font-family: var(--font-mono);
		font-size: 9px;
		letter-spacing: 0.1em;
		text-transform: uppercase;
		color: var(--sub-color);
	}

	.reviewed-vocabulary {
		width: 100%;
		margin: 10px 0 4px;
		padding: 4px;
		border-block: 1px solid var(--rule);
	}

	.reviewed-words {
		display: grid;
		grid-template-columns: repeat(2, minmax(0, 1fr));
		gap: 8px;
	}

	.reviewed-word {
		display: flex;
		flex-direction: column;
		align-items: flex-start;
		gap: 5px;
		min-width: 0;
		padding: 11px 12px;
		border: 1px solid var(--rule);
		background: color-mix(in srgb, var(--tier-color) 4%, transparent);
		text-align: left;
		text-decoration: none;
		transition:
			border-color 150ms ease,
			background 150ms ease;
	}

	.reviewed-word:hover {
		border-color: var(--tier-color);
		background: color-mix(in srgb, var(--tier-color) 8%, transparent);
	}

	.reviewed-lemma {
		max-width: 100%;
		overflow: hidden;
		font-family: var(--font-display);
		font-size: 18px;
		line-height: 1.1;
		color: var(--text-color);
		text-overflow: ellipsis;
		white-space: nowrap;
	}

	.reviewed-translation {
		max-width: 100%;
		overflow: hidden;
		font-family: var(--font-body);
		font-size: 12px;
		line-height: 1.3;
		color: var(--sub-color);
		text-overflow: ellipsis;
		white-space: nowrap;
	}

	.progress-stack {
		display: flex;
		width: 100%;
		flex-direction: column;
		gap: 7px;
		margin-top: 5px;
	}

	.progress-row {
		display: grid;
		grid-template-columns: 42px minmax(0, 1fr) auto;
		align-items: center;
		gap: 7px;
		width: 100%;
	}

	.progress-label,
	.progress-value {
		font-family: var(--font-mono);
		font-size: 8px;
		letter-spacing: 0.04em;
		text-transform: uppercase;
		white-space: nowrap;
	}

	.progress-label {
		color: var(--dim);
	}

	.progress-value {
		color: var(--sub-color);
		text-align: right;
	}

	.progress-track {
		display: flex;
		position: relative;
		width: 100%;
		height: 5px;
		overflow: hidden;
		border-radius: 999px;
		background: color-mix(in srgb, var(--sub-color) 15%, transparent);
	}

	.mastery-baseline {
		display: block;
		min-width: 0;
		height: 100%;
		background: var(--tier-color);
		transition: width 180ms ease;
	}

	.mastery-delta {
		position: absolute;
		top: 0;
		bottom: 0;
		min-width: 0;
		background: repeating-linear-gradient(
			90deg,
			var(--tier-color) 0 3px,
			transparent 3px 5px
		);
	}

	.mastery-delta.declined {
		background: repeating-linear-gradient(
			90deg,
			var(--error-color) 0 3px,
			transparent 3px 5px
		);
	}

	.reviewed-chips {
		display: flex;
		align-items: center;
		gap: 6px;
		flex-wrap: wrap;
		margin-top: 4px;
	}

	.tier-transition {
		display: inline-flex;
		align-items: center;
		gap: 5px;
	}

	.tier-arrow {
		font-family: var(--font-mono);
		font-size: 10px;
		color: var(--dim);
	}

	.reviewed-next {
		width: 100%;
		margin-top: 1px;
		padding-top: 6px;
		border-top: 1px solid color-mix(in srgb, var(--sub-color) 18%, transparent);
		font-family: var(--font-mono);
		font-size: 8px;
		letter-spacing: 0.04em;
		text-transform: uppercase;
		color: var(--sub-color);
	}

	.reviewed-next.unscheduled {
		color: var(--dim);
	}

	.recap-actions {
		display: flex;
		align-items: center;
		justify-content: center;
		gap: 12px;
		margin-top: 6px;
	}

	.recap-exit {
		text-decoration: none;
	}

	.source {
		margin: 0;
		display: flex;
		align-items: center;
		gap: 10px;
	}

	.source-label {
		font-family: var(--font-mono);
		font-size: 10px;
		letter-spacing: 0.1em;
		text-transform: uppercase;
		color: var(--dim);
	}

	.source-title {
		font-family: var(--font-display);
		font-style: italic;
		font-size: 15px;
		color: var(--sub-color);
		text-decoration: none;
	}

	.source-title:hover {
		color: var(--main-color);
	}

	.source-saved {
		font-family: var(--font-mono);
		font-size: 10px;
		color: var(--dim);
	}

	/* The passage the word was saved from. Context and target sentence stay at
	   the same full contrast so the added context remains easy to read. */
	.passage {
		margin: 0;
		font-family: var(--font-body);
		font-size: 24px;
		line-height: 2.05;
		color: var(--text-color);
		text-wrap: pretty;
	}

	.passage.centered {
		text-align: center;
	}

	.passage.answered {
		color: var(--text-color);
	}

	.dim {
		color: var(--text-color);
	}

	.focus {
		color: var(--text-color);
	}

	/* min-width is what keeps the paragraph from reflowing as characters are
	   typed -- the blank is already as wide as it will ever need to be. */
	.blank {
		display: inline-block;
		min-width: 128px;
		text-align: center;
		color: var(--main-color);
		border-bottom: 2px solid var(--main-color);
	}

	.blank.filled {
		font-weight: 600;
	}

	.blank.wrong {
		color: var(--error-color);
		border-bottom-color: var(--error-color);
	}

	.blank input {
		width: 100%;
		font-family: inherit;
		font-size: inherit;
		line-height: inherit;
		color: var(--main-color);
		caret-color: var(--text-color);
		background: none;
		border: none;
		padding: 0;
		text-align: center;
	}

	.blank input:focus {
		outline: none;
	}

	.attempt {
		font-family: var(--font-mono);
		font-size: 12px;
		color: var(--error-color);
		text-decoration: line-through;
		text-decoration-color: color-mix(in srgb, var(--error-color) 60%, transparent);
	}

	.review-target :global(.token) {
		font-weight: 600;
		color: var(--main-color);
	}

	.review-target.wrong-target :global(.token) {
		color: var(--error-color);
		text-decoration-color: var(--error-color);
	}

	.prompt-label {
		margin: 0;
		text-align: center;
		font-family: var(--font-mono);
		font-size: 10px;
		letter-spacing: 0.1em;
		text-transform: uppercase;
		color: var(--dim);
	}

	.prompt-lemma {
		margin: 0;
		font-family: var(--font-display);
		font-style: italic;
		font-size: 26px;
		text-align: center;
		color: var(--text-color);
	}

	.production-prompt {
		display: flex;
		flex-direction: column;
		gap: 8px;
	}

	.production-translation,
	.production-guidance,
	.production-stretch {
		margin: 0;
		text-align: center;
	}

	.production-translation {
		color: var(--sub-color);
	}

	.production-guidance {
		margin-top: 8px;
		color: var(--text-color);
	}

	.production-stretch {
		font-family: var(--font-mono);
		font-size: 10.5px;
		color: var(--dim);
	}

	.production-answer {
		width: 100%;
		box-sizing: border-box;
		resize: vertical;
		min-height: 112px;
		padding: 14px 16px;
		border: 1px solid var(--rule);
		border-radius: 4px;
		font: 18px/1.5 var(--font-body);
		color: var(--text-color);
		background: color-mix(in srgb, var(--sub-alt-color) 35%, var(--bg-color));
		caret-color: var(--main-color);
	}

	.production-answer:focus {
		outline: none;
		border-color: var(--main-color);
	}

	.options {
		display: grid;
		grid-template-columns: repeat(2, 1fr);
		gap: 10px;
	}

	.option {
		position: relative;
		display: block;
		font-family: var(--font-body);
		font-size: 16px;
		color: var(--text-color);
		background: none;
		border: 1px solid var(--rule);
		border-radius: 4px;
		padding: 11px 40px;
		cursor: pointer;
		text-align: center;
	}

	.option:hover:not(:disabled) {
		border-color: var(--main-color);
	}

	.option:disabled {
		cursor: default;
	}

	.option.correct-option {
		border-color: var(--main-color);
		color: var(--main-color);
	}

	.option.wrong-option {
		border-color: var(--error-color);
		color: var(--error-color);
	}

	.option-key {
		position: absolute;
		left: 12px;
		top: 50%;
		transform: translateY(-50%);
		display: inline-flex;
		align-items: center;
		justify-content: center;
		min-width: 18px;
		height: 18px;
		box-sizing: border-box;
		border: 1px solid var(--sub-color);
		border-radius: 4px;
		font-family: var(--font-mono);
		font-size: 11px;
		color: var(--sub-color);
	}

	.grammar {
		margin: 0;
		display: flex;
		align-items: center;
		gap: 10px;
	}

	.actions,
	.outcome {
		display: flex;
		align-items: center;
		gap: 14px;
		flex-wrap: wrap;
	}

	.button {
		display: inline-flex;
		align-items: center;
		justify-content: center;
		font-family: var(--font-mono);
		font-size: 12px;
		letter-spacing: 0.04em;
		text-transform: uppercase;
		border-radius: 4px;
		cursor: pointer;
	}

	.button.primary {
		gap: 8px;
		color: var(--bg-color);
		background: var(--main-color);
		border: 1px solid var(--main-color);
		padding: 9px 26px;
	}

	.button.primary:hover:not(:disabled) {
		background: color-mix(in srgb, var(--main-color) 92%, var(--text-color));
	}

	.badge {
		display: inline-flex;
		min-width: 1.125rem;
		height: 1.125rem;
		align-items: center;
		justify-content: center;
		padding: 0 0.3rem;
		border-radius: 999px;
		background: color-mix(in srgb, var(--bg-color) 80%, transparent);
		color: var(--main-color);
		font-size: 0.625rem;
		line-height: 1;
	}

	.badge.pending {
		font-family: var(--font-body);
		font-size: 0.75rem;
	}

	.button.primary:disabled {
		color: var(--sub-color);
		background: none;
		border-color: var(--sub-color);
		cursor: not-allowed;
	}

	.button.ghost {
		color: var(--sub-color);
		background: none;
		border: 1px solid color-mix(in srgb, var(--sub-color) 45%, transparent);
		padding: 9px 20px;
	}

	.button.ghost:hover:not(:disabled) {
		border-color: var(--sub-color);
	}

	.button.next {
		margin-left: auto;
	}

	.key-hint {
		margin-left: auto;
		font-family: var(--font-mono);
		font-size: 10.5px;
		color: var(--dim);
	}

	.outcome-pill {
		font-family: var(--font-mono);
		font-size: 11px;
		letter-spacing: 0.06em;
		text-transform: uppercase;
		color: var(--label-number);
		background: color-mix(in srgb, var(--label-number) 14%, transparent);
		border: 1px solid color-mix(in srgb, var(--label-number) 45%, transparent);
		border-radius: 999px;
		padding: 4px 10px;
	}

	.outcome-pill.missed {
		color: var(--error-color);
		background: color-mix(in srgb, var(--error-color) 14%, transparent);
		border-color: color-mix(in srgb, var(--error-color) 45%, transparent);
	}

	.outcome-note {
		font-family: var(--font-mono);
		font-size: 11px;
		color: var(--sub-color);
	}

	.hint {
		margin: 0;
		font-family: var(--font-mono);
		font-size: 11px;
		color: var(--sub-color);
	}

	.hint.error {
		color: var(--error-color);
	}

	.session-footer {
		display: flex;
		align-items: stretch;
		font-family: var(--font-mono);
		font-size: 10.5px;
		color: var(--dim);
	}

	.session-stats {
		flex: 1 1 0;
		display: flex;
		align-items: center;
		gap: 26px;
		flex-wrap: wrap;
		/* The settings footer determines the row height, exactly as it does in
		   the text panel. These stats only need horizontal breathing room. */
		padding: 0 44px;
		border-top: 1px solid var(--rule);
	}

	.stat {
		display: flex;
		align-items: center;
		gap: 7px;
	}

	/* This is the study panel's exact right-hand footprint. Its background,
	   divider, and inner StudySettings footer make the route transition read
	   like the panel has simply continued along the bottom edge. */
	.practice-settings {
		flex: 0 0 19.75rem;
		/* Settings in the text panel inherit the document font size. Keeping
		   that same inherited line box matters for the sign-out form's button
		   baseline; the other two controls set their own font size. */
		font-size: 1rem;
		background: var(--sub-alt-color);
		border-left: 1px solid color-mix(in srgb, var(--sub-color) 50%, transparent);
	}

	/* Match the study panel's compact rail at the same breakpoint. */
	@media (max-width: 1100px) {
		.practice-settings {
			flex-basis: 68px;
		}
	}

	.stat-value {
		color: var(--main-color);
	}

	.stat-label {
		font-size: 10px;
		letter-spacing: 0.1em;
		text-transform: uppercase;
	}

	.streak-count {
		font-family: var(--font-display);
		font-size: 18px;
		line-height: 1;
		color: var(--main-color);
	}

	.meter {
		display: flex;
		align-items: flex-end;
		gap: 2px;
	}

	.bar {
		width: 3px;
		background: var(--main-color);
	}

	.bar.newest {
		animation: pulse 1.8s ease-in-out infinite;
	}

	@keyframes pulse {
		0%,
		100% {
			opacity: 1;
		}
		50% {
			opacity: 0.55;
		}
	}

	@media (max-width: 720px) {
		header,
		.session-stats {
			padding-inline: 20px;
		}

		.stage {
			padding-inline: 20px;
		}

		.passage {
			font-size: 20px;
		}

		.options {
			grid-template-columns: 1fr;
		}

		.recap {
			padding: 36px 22px;
		}

		.reviewed-words {
			grid-template-columns: 1fr;
		}

		.recap-actions {
			width: 100%;
			flex-direction: column;
		}

		.recap-actions .button {
			width: 100%;
			justify-content: center;
		}
	}
</style>
