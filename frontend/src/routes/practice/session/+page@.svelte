<script lang="ts">
	import { onMount, untrack } from 'svelte';
	import { deserialize } from '$app/forms';
	import { goto } from '$app/navigation';
	import HoverToken from '$lib/HoverToken.svelte';
	import ExitControl from '$lib/ExitControl.svelte';
	import AudioContextPlayer from '$lib/AudioContextPlayer.svelte';
	import MorphologyChip from '$lib/MorphologyChip.svelte';
	import PosChip from '$lib/PosChip.svelte';
	import StrengthChip from '$lib/StrengthChip.svelte';
	import SessionArc, { type ArcItem } from '$lib/SessionArc.svelte';
	import StudySettings from '$lib/StudySettings.svelte';
	import { m } from '$lib/paraglide/messages.js';
	import { APP_NAME } from '$lib/brand';
	import { readReturnTo } from '$lib/returnTo';
	import { getLocale } from '$lib/paraglide/runtime.js';
	import { buildSegments } from '$lib/segments';
	import {
		CheckResult,
		ReviewMode,
		type ReviewCard,
		type UserWord
	} from '$lib/gen/vocab/v1/vocab_pb';
	import type { Text, Token } from '$lib/gen/text/v1/text_pb';
	import type { PageData } from './$types';
	import { captureAnalytics } from '$lib/analytics';
	import Button from '$lib/ui/Button.svelte';
	import { gradeLocally, isAccentSlip } from '$lib/practice/grading';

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
	});

	let answer = $state('');
	let attempt = $state('');
	let isRetry = $state(false);
	let feedback = $state<'close' | 'wrong' | null>(null);
	let correctAnswer = $state('');
	// The correctly accented spelling, set when an answer was accepted
	// despite missing accents (counts slightly less on the server).
	let accentNote = $state('');
	let tierMove = $state<TierMove | null>(null);
	let submitting = $state(false);
	let errorMessage = $state('');
	let shownAt = $state(Date.now());
	let inputEl: HTMLInputElement | HTMLTextAreaElement | undefined = $state();
	let reviewText = $state<Text | null>(null);
	let reviewTokenPosition = $state<number | null>(null);
	let savedSenses = $state<Record<string, string>>({});
	// Bumped whenever the runner moves to another card, so a background save
	// or passage fetch that resolves late can tell its card is gone.
	let cardEpoch = 0;

	type SubmitData = {
		result: CheckResult;
		correctAnswer?: string;
		word?: UserWord;
		contextTextId?: string;
		contextTokenPosition?: number;
	};
	type TextProgress = { text: Text; savedSenses: Record<string, string> };

	// Answers are graded locally (see $lib/practice/grading) and recorded in
	// the background. Saves run one at a time: SubmitAnswer closes the
	// practice session when its last item completes, and two concurrent
	// transactions could each miss the other's completion.
	let saveChain: Promise<unknown> = Promise.resolve();
	let pendingSaves = $state(0);
	let failedSaves = $state<FormData[]>([]);

	const total = $derived(originalCards.length);
	const currentIndex = $derived(total - queue.length);
	// The roster as arc segments: section carries the 2 / focus / rest grouping,
	// outcome/completed carry the fill. Parallel to `outcomes` by index.
	const arcItems = $derived<ArcItem[]>(
		originalCards.map((c, i) => {
			const o = outcomes[i];
			return {
				section: c.section || 'transfer',
				completed: o !== 'pending',
				outcome: o === 'correct' ? 'correct' : o === 'wrong' ? 'wrong' : ''
			};
		})
	);
	const card = $derived(queue[0] ?? null);
	const context = $derived(card?.context ?? null);
	const currentSection = $derived(card?.section ?? 'transfer');
	const sectionCards = $derived(originalCards.filter((item) => item.section === currentSection));
	const sectionPosition = $derived.by(() => {
		if (!card) return 0;
		const position = sectionCards.findIndex((item) => item.id === card.id);
		return position < 0 ? 0 : position + 1;
	});
	const done = $derived(feedback === 'wrong' || (feedback === null && correctAnswer !== ''));
	const sessionFinished = $derived(total > 0 && queue.length === 0);
	// A resumed session knows that earlier items were completed, but not their
	// result. Keep this visit's accuracy honest rather than counting those as
	// misses through a zero numerator.
	const answeredCount = $derived(
		outcomes.filter((outcome) => outcome === 'correct' || outcome === 'wrong').length
	);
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

	$effect(() => {
		if (!sessionFinished || !data.sessionId) return;
		const dedupeKey = `analytics:practice-completed:${data.sessionId}`;
		if (sessionStorage.getItem(dedupeKey)) return;
		const captured = captureAnalytics('practice session completed', {
			practice_session_id: data.sessionId,
			total_items: total,
			answered_this_visit: answeredCount,
			correct_this_visit: correctCount,
			accuracy_percent: accuracy,
			has_anchor_text: data.anchorTextId !== ''
		});
		if (captured) sessionStorage.setItem(dedupeKey, '1');
	});

	// A finished set is a route now, not an in-page screen: hand off to
	// /practice/<sessionId>, which renders the resolved manifest inside the
	// hub shell. replaceState so Back skips the spent runner.
	// Waits for background saves: the recap reads what the server recorded.
	$effect(() => {
		if (sessionFinished && data.sessionId && pendingSaves === 0 && failedSaves.length === 0) {
			void goto(`/practice/${data.sessionId}`, { replaceState: true });
		}
	});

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

	// Load the source passage while the learner is still answering, so the
	// post-answer view has it by the time the verdict is in.
	$effect(() => {
		const textId = card?.context?.textId;
		if (textId) void prefetchText(textId);
	});

	const statusLabels: Record<string, () => string> = {
		new: m.practiceStatusNew,
		learning: m.practiceStatusLearning,
		familiar: m.practiceStatusFamiliar,
		strong: m.practiceStatusStrong,
		known: m.practiceStatusKnown
	};
	const statusRank: Record<string, number> = { new: 0, learning: 1, familiar: 2, strong: 3, known: 4 };

	function statusText(status: string | undefined) {
		return statusLabels[status ?? '']?.() ?? status ?? '';
	}

	function tierDirection(from: string, to: string): string {
		return (statusRank[to] ?? 0) < (statusRank[from] ?? 0) ? '↓' : '↑';
	}

	function resetForNextCard() {
		answer = '';
		attempt = '';
		isRetry = false;
		feedback = null;
		correctAnswer = '';
		accentNote = '';
		tierMove = null;
		errorMessage = '';
		reviewText = null;
		reviewTokenPosition = null;
		savedSenses = {};
		shownAt = Date.now();
		cardEpoch += 1;
	}

	const textPrefetches = new Map<string, Promise<TextProgress | null>>();

	function prefetchText(textId: string): Promise<TextProgress | null> {
		let pending = textPrefetches.get(textId);
		if (!pending) {
			pending = fetch(`/submit/text/${encodeURIComponent(textId)}`, {
				headers: { accept: 'application/json' },
				cache: 'no-store'
			})
				.then((response) => (response.ok ? (response.json() as Promise<TextProgress>) : null))
				.catch(() => null);
			textPrefetches.set(textId, pending);
		}
		return pending;
	}

	async function postAnswer(formData: FormData): Promise<SubmitData> {
		// Retrying is safe: a save that committed but lost its response fails
		// the retry's session-item check and rolls back, rather than recording
		// the answer twice.
		const backoffMs = [0, 500, 1500];
		let lastError: unknown;
		for (const delay of backoffMs) {
			if (delay > 0) await new Promise((resolve) => setTimeout(resolve, delay));
			try {
				const response = await fetch('?/submitAnswer', { method: 'POST', body: formData });
				const result = deserialize(await response.text());
				if (result.type === 'success') return result.data as SubmitData;
				lastError = new Error(`submit answer: ${result.type}`);
			} catch (error) {
				lastError = error;
			}
		}
		throw lastError;
	}

	function enqueueSave(formData: FormData): Promise<SubmitData> {
		pendingSaves += 1;
		const save = saveChain.then(() => postAnswer(formData));
		saveChain = save
			.catch(() => {
				failedSaves = [...failedSaves, formData];
			})
			.finally(() => {
				pendingSaves -= 1;
			});
		return save;
	}

	function retryFailedSaves() {
		const retrying = failedSaves;
		failedSaves = [];
		for (const formData of retrying) void enqueueSave(formData);
	}

	// Server-only enrichments of an answered card: the tier move and the
	// source passage. Dropped if the learner has already moved on.
	async function applySaved(reviewed: ReviewCard, epoch: number, saved: SubmitData) {
		if (epoch !== cardEpoch) return;
		if (reviewed.word?.lemma) {
			tierMove = {
				lemma: reviewed.word.lemma,
				from: reviewed.word.status ?? '',
				to: saved.word?.status ?? reviewed.word.status ?? '',
				nextReviewAt: saved.word?.nextReviewAt ?? ''
			};
		}

		// The server confirms the passage is still valid for this card
		// (contextTextId is empty when the saved token no longer matches), so
		// only a confirmed id is rendered, even if it was prefetched.
		const textId = saved.contextTextId ?? '';
		if (textId === '') return;
		const progress = await prefetchText(textId);
		// Consumed: the next card from this text refetches, picking up any
		// words saved from this passage in the meantime.
		textPrefetches.delete(textId);
		if (epoch !== cardEpoch || !progress) return;
		reviewText = progress.text;
		reviewTokenPosition = saved.contextTokenPosition ?? null;
		savedSenses = { ...progress.savedSenses };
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
			outcomes[currentIndex] = 'completed';
			queue = queue.slice(1);
			resetForNextCard();
		} catch {
			errorMessage = m.practiceErrorGeneric();
		} finally {
			submitting = false;
		}
	}

	function advance() {
		queue = queue.slice(1);
		resetForNextCard();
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
		if (!card || submitting || done || (!giveUp && answer.trim() === '')) return;
		errorMessage = '';

		const reviewed = card;
		const epoch = cardEpoch;
		const submitted = giveUp ? '' : answer;
		const latencyMs = Date.now() - shownAt;
		const formData = new FormData();
		formData.set('userWordId', reviewed.word?.id ?? '');
		formData.set('reviewCardId', reviewed.id ?? '');
		formData.set('practiceSessionItemId', reviewed.practiceSessionItemId);
		formData.set('answer', submitted);
		formData.set('isRetry', String(giveUp ? true : isRetry));
		formData.set('latencyMs', String(latencyMs));
		formData.set('wordContextId', reviewed.wordContextId);
		formData.set('mode', String(reviewed.mode));

		const local = gradeLocally(reviewed, submitted);
		if (local !== null) {
			// A first close attempt is non-terminal and the server records
			// nothing for it, so it needs no round trip at all.
			if (local === CheckResult.CLOSE && !isRetry && !giveUp && !isAccentSlip(submitted, reviewed.answer)) {
				applyVerdict(local, '', giveUp, latencyMs);
				return;
			}
			applyVerdict(local, reviewed.answer, giveUp, latencyMs);
			enqueueSave(formData).then(
				(saved) => {
					if (saved.result !== local) {
						captureAnalytics('practice grade mismatch', {
							review_card_id: reviewed.id,
							mode: ReviewMode[reviewed.mode],
							local_result: CheckResult[local],
							server_result: CheckResult[saved.result]
						});
					}
					void applySaved(reviewed, epoch, saved);
				},
				() => {
					// Surfaced through failedSaves; the verdict already shown stands.
				}
			);
			return;
		}

		// No local verdict (a card persisted without its answer, or a typed-
		// recognition miss only the server's dictionary check can settle):
		// wait for the server, as before.
		submitting = true;
		try {
			const saved = await enqueueSave(formData);
			applyVerdict(saved.result, saved.correctAnswer ?? '', giveUp, latencyMs);
			void applySaved(reviewed, epoch, saved);
		} catch {
			// This card's save is already queued for retry; do not add a second.
			failedSaves = failedSaves.filter((pending) => pending !== formData);
			errorMessage = m.practiceErrorGeneric();
		} finally {
			submitting = false;
		}
	}

	function applyVerdict(result: CheckResult, revealed: string, giveUp: boolean, latencyMs: number) {
		if (!card) return;
		const accentSlip = result === CheckResult.CLOSE && !giveUp && isAccentSlip(answer, revealed);
		if (result === CheckResult.CLOSE && !isRetry && !giveUp && !accentSlip) {
			feedback = 'close';
			answer = '';
			isRetry = true;
			inputEl?.focus();
			return;
		}

		if (accentSlip) {
			feedback = null;
			correctAnswer = revealed;
			accentNote = revealed;
			outcomes[currentIndex] = 'correct';
			combo += 1;
			correctCount += 1;
		} else if (result === CheckResult.EXACT && !giveUp) {
			feedback = null;
			correctAnswer = answer; // non-empty sentinel so `done` flips true
			outcomes[currentIndex] = 'correct';
			combo += 1;
			correctCount += 1;
		} else {
			feedback = 'wrong';
			attempt = giveUp ? '' : answer.trim();
			correctAnswer = revealed;
			outcomes[currentIndex] = 'wrong';
			combo = 0;
		}

		latencies = [...latencies, latencyMs];
		const textId = card.context?.textId ?? '';
		if (textId !== '' && !sourceTextIds.includes(textId)) {
			sourceTextIds = [...sourceTextIds, textId];
		}
	}
</script>

<svelte:window onkeydown={handleKeydown} />

<svelte:head>
	<title>{m.practiceEyebrow()} · {APP_NAME}</title>
</svelte:head>

<div class="screen">
	<header>
		<span class="eyebrow">{m.practiceEyebrow()}</span>
		{#if total > 0}
			<SessionArc
				items={arcItems}
				size="runner"
				variant="live"
				current={currentIndex}
				emphasizeCurrent
			/>
			<span class="counter">{Math.min(currentIndex + 1, total)} / {total}</span>
		{:else}
			<span class="arc-spacer"></span>
		{/if}
		<div class="header-controls">
			<ExitControl href={returnHref} label={m.exitLabel()} />
		</div>
	</header>

	<div class="stage">
		{#if total === 0}
			<p class="quiet">{m.practiceEmptyState()}</p>
		{:else if sessionFinished && failedSaves.length > 0}
			<p class="hint error">
				{m.practiceSaveFailed()}
				<button type="button" class="link-button" onclick={retryFailedSaves}>
					{m.practiceSaveRetry()}
				</button>
			</p>
		{:else if !sessionFinished && card}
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
				{#if failedSaves.length > 0}
					<p class="hint error">
						{m.practiceSaveFailed()}
						<button type="button" class="link-button" onclick={retryFailedSaves}>
							{m.practiceSaveRetry()}
						</button>
					</p>
				{/if}

				{#if card.mode === ReviewMode.PRODUCTION}
					<div class="actions production-actions">
						<Button type="submit" disabled={submitting || answer.trim() === ''}>
							{submitting ? m.practiceProductionSubmitting() : m.practiceProductionSubmit()}
						</Button>
						<Button
							variant="secondary"
							disabled={submitting}
							onclick={() => submitProduction(true)}
						>
							{m.practiceProductionSkip()}
						</Button>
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
						{#if accentNote !== ''}
							<span class="outcome-note">{m.practiceAccentNote({ answer: accentNote })}</span>
						{/if}
						{#if card.mode === ReviewMode.TYPED_RECOGNITION &&
							feedback !== 'wrong' &&
							card.word?.lemma &&
							correctAnswer !== card.word.lemma}
							<span class="outcome-note">
								{m.practiceAlternativeAccepted({ lemma: card.word.lemma })}
							</span>
						{/if}
						{#if tierMove && tierMove.nextReviewAt}
							<span class="outcome-note">
								{#if tierMove.to !== tierMove.from}
									{m.practiceTierMove({
										lemma: tierMove.lemma,
										direction: tierDirection(tierMove.from, tierMove.to),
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
						<Button type="submit" class="next">{m.practiceNextButton()}</Button>
					</div>
				{:else}
					<div class="actions">
						{#if card.mode !== ReviewMode.RECOGNITION}
							<Button type="submit" disabled={submitting || answer.trim() === ''}>
								{m.practiceCheckButton()}
							</Button>
						{/if}
						<Button variant="secondary" disabled={submitting} onclick={() => submit(true)}>
							{m.practiceGiveUpButton()}
						</Button>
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
		font-size: var(--text-label-sm);
		letter-spacing: var(--tracking-label);
		text-transform: uppercase;
		color: var(--sub-color);
	}

	/* SessionArc renders the roster shape; the spacer just holds its flex slot
	   in the header when there is no session yet. */
	.arc-spacer {
		flex: 1;
		min-width: 0;
	}

	.counter {
		font-family: var(--font-mono);
		font-size: var(--text-label-sm);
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
		font-size: var(--text-label-sm);
		letter-spacing: var(--tracking-label);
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

	.source {
		margin: 0;
		display: flex;
		align-items: center;
		gap: 10px;
	}

	.source-label {
		font-family: var(--font-mono);
		font-size: var(--text-label-sm);
		letter-spacing: var(--tracking-label);
		text-transform: uppercase;
		color: var(--dim);
	}

	.source-title {
		font-family: var(--font-display);
		font-style: italic;
		font-size: var(--text-body);
		color: var(--sub-color);
		text-decoration: none;
	}

	.source-title:hover {
		color: var(--main-color);
	}

	.source-saved {
		font-family: var(--font-mono);
		font-size: var(--text-label-sm);
		color: var(--dim);
	}

	/* The passage the word was saved from. Context and target sentence stay at
	   the same full contrast so the added context remains easy to read. */
	.passage {
		margin: 0;
		font-family: var(--font-body);
		font-size: var(--text-title-md);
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
		font-size: var(--text-label-md);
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
		font-size: var(--text-label-sm);
		letter-spacing: var(--tracking-label);
		text-transform: uppercase;
		color: var(--dim);
	}

	.prompt-lemma {
		margin: 0;
		font-family: var(--font-display);
		font-style: italic;
		font-size: var(--text-title-lg);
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
		font-size: var(--text-label-sm);
		color: var(--dim);
	}

	.production-answer {
		width: 100%;
		box-sizing: border-box;
		resize: vertical;
		min-height: 112px;
		padding: 14px 16px;
		border: 1px solid var(--rule);
		border-radius: var(--radius-sm);
		font-family: var(--font-body);
		font-size: var(--text-title-sm);
		line-height: 1.5;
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
		font-size: var(--text-body);
		color: var(--text-color);
		background: none;
		border: 1px solid var(--rule);
		border-radius: var(--radius-sm);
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
		border-radius: var(--radius-sm);
		font-family: var(--font-mono);
		font-size: var(--text-label-md);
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

	.actions :global(.btn.next),
	.outcome :global(.btn.next) {
		margin-left: auto;
	}

	.key-hint {
		margin-left: auto;
		font-family: var(--font-mono);
		font-size: var(--text-label-sm);
		color: var(--dim);
	}

	.outcome-pill {
		font-family: var(--font-mono);
		font-size: var(--text-label-md);
		letter-spacing: var(--tracking-label);
		text-transform: uppercase;
		color: var(--success-color);
		background: color-mix(in srgb, var(--success-color) 14%, transparent);
		border: 1px solid color-mix(in srgb, var(--success-color) 45%, transparent);
		border-radius: var(--radius-pill);
		padding: 4px 10px;
	}

	.outcome-pill.missed {
		color: var(--error-color);
		background: color-mix(in srgb, var(--error-color) 14%, transparent);
		border-color: color-mix(in srgb, var(--error-color) 45%, transparent);
	}

	.outcome-note {
		font-family: var(--font-mono);
		font-size: var(--text-label-md);
		color: var(--sub-color);
	}

	.hint {
		margin: 0;
		font-family: var(--font-mono);
		font-size: var(--text-label-md);
		color: var(--sub-color);
	}

	.hint.error {
		color: var(--error-color);
	}

	.link-button {
		padding: 0;
		border: 0;
		background: none;
		font: inherit;
		color: inherit;
		text-decoration: underline;
		cursor: pointer;
	}

	.session-footer {
		display: flex;
		align-items: stretch;
		font-family: var(--font-mono);
		font-size: var(--text-label-sm);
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
		font-size: var(--text-body);
		background: var(--sub-alt-color);
		border-left: 1px solid color-mix(in srgb, var(--sub-color) 50%, transparent);
	}

	.stat-value {
		color: var(--main-color);
	}

	.stat-label {
		font-size: var(--text-label-sm);
		letter-spacing: var(--tracking-label);
		text-transform: uppercase;
	}

	.streak-count {
		font-family: var(--font-display);
		font-size: var(--text-title-sm);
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

	@media (max-width: 700px) {
		header,
		.session-stats,
		.stage {
			padding-inline: 20px;
		}

		.screen {
			min-height: 100dvh;
		}

		/* Top-anchored + scrollable so tall PRODUCTION / answered-cloze cards
		   are never clipped and a focused input can scroll above the on-screen
		   keyboard. justify-content:center + overflow clips both ends, so
		   flex-start is required here. */
		.stage {
			justify-content: flex-start;
			overflow-y: auto;
			-webkit-overflow-scrolling: touch;
			padding-block: 24px;
		}

		.column {
			gap: 18px;
		}

		.passage {
			font-size: var(--text-title-md);
			line-height: 1.6;
		}

		/* 128px + text overflows a ~280px content box on a small phone; the
		   blank still can't reflow as you type at 88px. */
		.blank {
			min-width: 88px;
		}

		.options {
			grid-template-columns: 1fr;
		}

		.option {
			padding: 12px 16px;
			min-height: 44px;
			box-sizing: border-box;
		}

		/* Keyboard-only affordances: the numeric keycap maps to number-key
		   shortcuts that don't exist on touch; the hint text is "press Enter". */
		.option-key,
		.key-hint {
			display: none;
		}

		/* StrengthChip + PosChip + two MorphologyChips can exceed a phone row. */
		.grammar {
			flex-wrap: wrap;
		}

		.actions,
		.outcome,
		.actions.production-actions {
			flex-direction: column;
			align-items: stretch;
			gap: 10px;
		}

		.actions :global(.btn),
		.outcome :global(.btn) {
			width: 100%;
			min-height: var(--control-h-touch);
		}

		.actions :global(.btn.next),
		.outcome :global(.btn.next) {
			margin-left: 0;
		}

		/* Hide the live stat row (streak / accuracy / pace / passages) -- the
		   header SessionArc + "n / total" counter already carry progress. The
		   settings strip must stay reachable (this route deliberately owns
		   theme / language / sign-out), so it takes the full width instead. */
		.session-stats {
			display: none;
		}

		.practice-settings {
			flex: 1 1 auto;
			border-left: none;
			border-top: 1px solid color-mix(in srgb, var(--sub-color) 50%, transparent);
		}

	}
</style>
