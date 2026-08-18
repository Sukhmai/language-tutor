<script lang="ts">
	import { onDestroy, onMount, untrack } from 'svelte';
	import { deserialize } from '$app/forms';
	import { m } from '$lib/paraglide/messages.js';
	import { CheckResult, ReviewMode, type ReviewCard } from '$lib/gen/vocab/v1/vocab_pb';
	import type { PageData } from './$types';

	let { data }: { data: PageData } = $props();

	type Outcome = 'pending' | 'correct' | 'wrong';
	type LevelUp = { lemma: string; from: string; to: string };

	// A card graded "Again" is rescheduled by FSRS a few minutes out, not
	// dropped -- it should resurface in *this* session once it's due again,
	// the way Anki's learning steps do, rather than only reappearing next
	// time the page happens to be reloaded.
	const DUE_POLL_INTERVAL_MS = 30_000;

	// The fixed roster for this session -- pips/recap are computed against
	// this, never against `queue` (which shrinks as cards are answered).
	// Re-seeded only when the due-set itself changes (a genuinely new
	// session/load()), not when the poll below appends newly-redue cards.
	let lastLoadedIds = untrack(() => data.cards.map((c) => c.id).join(','));
	let originalCards = $state<ReviewCard[]>(untrack(() => [...data.cards]));
	let queue = $state<ReviewCard[]>(untrack(() => [...data.cards]));
	let outcomes = $state<Outcome[]>(untrack(() => data.cards.map(() => 'pending')));
	let leveledUp = $state<LevelUp[]>([]);
	let combo = $state(0);
	let bestCombo = $state(0);
	let correctCount = $state(0);

	$effect(() => {
		const incomingIds = data.cards.map((c) => c.id).join(',');
		if (incomingIds === lastLoadedIds) return;
		lastLoadedIds = incomingIds;

		originalCards = [...data.cards];
		queue = [...data.cards];
		outcomes = data.cards.map(() => 'pending');
		leveledUp = [];
		combo = 0;
		bestCombo = 0;
		correctCount = 0;
	});

	// Polls for cards that have become newly due (most notably a just-failed
	// card coming back off its short FSRS relearning step) and appends any
	// not already sitting in the queue. Cards already answered correctly, or
	// still pending, aren't due again yet so the backend won't return them --
	// the id filter below is just belt-and-suspenders against a double-add.
	async function pollDueWords() {
		// Don't yank the user back into practice once they've reached the
		// recap screen -- they've deliberately stopped for this session.
		if (sessionFinished) return;
		if (typeof document !== 'undefined' && document.hidden) return;
		try {
			const response = await fetch('?/refreshDue', { method: 'POST' });
			const result = deserialize(await response.text());
			if (result.type !== 'success') return;
			const fresh = ((result.data as { cards?: ReviewCard[] })?.cards ?? []) as ReviewCard[];
			const queuedIds = new Set(queue.map((c) => c.id));
			const newCards = fresh.filter((c) => c.id && !queuedIds.has(c.id));
			if (newCards.length === 0) return;

			queue = [...queue, ...newCards];
			originalCards = [...originalCards, ...newCards];
			outcomes = [...outcomes, ...newCards.map(() => 'pending' as const)];
		} catch {
			// Best-effort -- a missed poll just means the card resurfaces on
			// the next one instead.
		}
	}

	let refreshTimer: ReturnType<typeof setInterval> | undefined;
	onMount(() => {
		refreshTimer = setInterval(pollDueWords, DUE_POLL_INTERVAL_MS);
	});
	onDestroy(() => {
		if (refreshTimer) clearInterval(refreshTimer);
	});

	let answer = $state('');
	let isRetry = $state(false);
	let feedback = $state<'close' | 'wrong' | null>(null);
	let correctAnswer = $state('');
	let submitting = $state(false);
	let errorMessage = $state('');
	let shownAt = $state(Date.now());
	let inputEl: HTMLInputElement | undefined = $state();

	const total = $derived(originalCards.length);
	const currentIndex = $derived(total - queue.length);
	const card = $derived(queue[0] ?? null);
	const done = $derived(feedback === 'wrong' || (feedback === null && correctAnswer !== ''));
	const sessionFinished = $derived(total > 0 && queue.length === 0);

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

	function resetForNextCard() {
		answer = '';
		isRetry = false;
		feedback = null;
		correctAnswer = '';
		errorMessage = '';
		shownAt = Date.now();
	}

	function advance() {
		queue = queue.slice(1);
		resetForNextCard();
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

		const formData = new FormData();
		formData.set('userWordId', card.word?.id ?? '');
		formData.set('reviewCardId', card.id ?? '');
		formData.set('answer', giveUp ? '' : answer);
		formData.set('isRetry', String(giveUp ? true : isRetry));
		formData.set('latencyMs', String(Date.now() - shownAt));
		formData.set('wordContextId', card.wordContextId);
		formData.set('mode', String(card.mode));

		try {
			const response = await fetch('?/submitAnswer', { method: 'POST', body: formData });
			const result = deserialize(await response.text());
			if (result.type !== 'success') {
				throw new Error('submit failed');
			}

			const { result: checkResult, correctAnswer: revealed, word: updatedWord } = result.data as {
				result: CheckResult;
				correctAnswer?: string;
				word?: { status?: string };
			};

			if (checkResult === CheckResult.CLOSE && !isRetry && !giveUp) {
				feedback = 'close';
				answer = '';
				isRetry = true;
				inputEl?.focus();
				return;
			}

			if (checkResult === CheckResult.EXACT && !giveUp) {
				feedback = null;
				correctAnswer = answer; // non-empty sentinel so `done` flips true
				outcomes[currentIndex] = 'correct';
				combo += 1;
				bestCombo = Math.max(bestCombo, combo);
				correctCount += 1;

				const before = card.word?.status ?? '';
				const after = updatedWord?.status ?? before;
				if (after !== before && card.word?.lemma) {
					leveledUp.push({ lemma: card.word.lemma, from: before, to: after });
				}
			} else {
				feedback = 'wrong';
				correctAnswer = revealed ?? '';
				outcomes[currentIndex] = 'wrong';
				combo = 0;
			}
		} catch {
			errorMessage = m.practiceErrorGeneric();
		} finally {
			submitting = false;
		}
	}
</script>

<svelte:head>
	<title>{m.practiceEyebrow()}</title>
</svelte:head>

<div class="stage">
	{#if total === 0}
		<div class="session-card">
			<p class="empty">{m.practiceEmptyState()}</p>
		</div>
	{:else if sessionFinished}
		<div class="session-card recap-card">
			<p class="recap-title">{m.practiceRecapTitle()}</p>

			<div class="recap-stats">
				<div class="stat">
					<span class="stat-value">{correctCount}/{total}</span>
					<span class="stat-label">{m.practiceRecapReviewedLabel()}</span>
				</div>
				<div class="stat">
					<span class="stat-value">{Math.round((correctCount / total) * 100)}%</span>
					<span class="stat-label">{m.practiceRecapAccuracyLabel()}</span>
				</div>
				<div class="stat">
					<span class="stat-value">{bestCombo}</span>
					<span class="stat-label">{m.practiceRecapBestComboLabel()}</span>
				</div>
			</div>

			{#if leveledUp.length > 0}
				<div class="leveled-up">
					<p class="leveled-up-title">{m.practiceRecapLeveledUpTitle()}</p>
					<ul>
						{#each leveledUp as w, i (i)}
							<li>
								<span class="lemma">{w.lemma}</span>
								<span class="status-pill status-{w.from}">{statusLabels[w.from]?.() ?? w.from}</span>
								<span class="arrow" aria-hidden="true">→</span>
								<span class="status-pill status-{w.to}">{statusLabels[w.to]?.() ?? w.to}</span>
							</li>
						{/each}
					</ul>
				</div>
			{/if}

			<a href="/" class="action-button">{m.practiceRecapDoneButton()}</a>
		</div>
	{:else if card}
		<div class="pips" role="progressbar" aria-valuenow={currentIndex + 1} aria-valuemax={total}>
			{#each outcomes as outcome, i (i)}
				<span
					class="pip"
					class:correct={outcome === 'correct'}
					class:wrong={outcome === 'wrong'}
					class:current={i === currentIndex}
				></span>
			{/each}
		</div>

		<div class="session-card">
			<div class="card-header">
				<span class="status-pill status-{card.word?.status}">
					{statusLabels[card.word?.status ?? '']?.() ?? card.word?.status}
				</span>
				{#if combo > 1}
					{#key combo}
						<span class="combo">{m.practiceComboLabel({ count: combo })}</span>
					{/key}
				{/if}
			</div>

			<form
				onsubmit={(e) => {
					e.preventDefault();
					if (done) {
						advance();
					} else {
						submit();
					}
				}}
			>
				{#if card.mode === ReviewMode.RECOGNITION}
					<p class="prompt-lemma">{card.word?.lemma}</p>
					<div class="options" role="group" aria-label={m.practiceRecognitionPrompt()}>
						{#each card.options as option (option)}
							<button
								type="button"
								class="option-button"
								class:correct-option={done && option === correctAnswer}
								class:wrong-option={done && feedback === 'wrong' && option === answer}
								disabled={submitting || done}
								onclick={() => selectOption(option)}
							>
								{option}
							</button>
						{/each}
					</div>
				{:else}
					<p class="sentence">
						{card.snippetBefore}<span class="blank">
							{#if done}
								<span class="revealed" class:wrong={feedback === 'wrong'}>{correctAnswer}</span>
							{:else}
								<input
									bind:this={inputEl}
									bind:value={answer}
									type="text"
									autocomplete="off"
									autocapitalize="off"
									spellcheck="false"
									disabled={submitting}
								/>
							{/if}
						</span>{card.snippetAfter}
					</p>
				{/if}

				{#if feedback === 'close'}
					<p class="hint">{m.practiceCloseRetry()}</p>
				{:else if feedback === 'wrong'}
					<p class="hint wrong">{m.practiceCorrectAnswer({ answer: correctAnswer })}</p>
				{/if}

				{#if errorMessage}
					<p class="error">{errorMessage}</p>
				{/if}

				<div class="actions">
					{#if !done}
						<button
							type="button"
							class="action-button give-up"
							disabled={submitting}
							onclick={() => submit(true)}
						>
							{m.practiceGiveUpButton()}
						</button>
					{/if}
					{#if done || card.mode !== ReviewMode.RECOGNITION}
						<button
							type="submit"
							class="action-button"
							disabled={submitting || (!done && answer.trim() === '')}
						>
							{done ? m.practiceNextButton() : m.practiceCheckButton()}
						</button>
					{/if}
				</div>
			</form>
		</div>
	{/if}
</div>

<style>
	.stage {
		display: flex;
		flex-direction: column;
		align-items: center;
		justify-content: center;
		gap: 1.25rem;
		min-height: 100vh;
		padding: 4rem 1.5rem;
	}

	.pips {
		display: flex;
		gap: 0.3rem;
		width: 100%;
		max-width: 39rem;
	}

	.pip {
		flex: 1 1 0;
		height: 0.3rem;
		border-radius: 999px;
		background: var(--sub-alt-color);
		border: 1px solid var(--sub-color);
		opacity: 0.5;
	}

	.pip.current {
		opacity: 1;
		border-color: var(--main-color);
	}

	.pip.correct {
		background: var(--main-color);
		border-color: var(--main-color);
		opacity: 1;
	}

	.pip.wrong {
		background: var(--error-color);
		border-color: var(--error-color);
		opacity: 1;
	}

	.session-card {
		width: 100%;
		max-width: 39rem;
		display: flex;
		flex-direction: column;
		gap: 1.25rem;
		background: var(--sub-alt-color);
		border: 1px solid var(--sub-color);
		border-radius: 0.75rem;
		padding: 2.25rem 2rem;
	}

	.empty {
		margin: 0;
		text-align: center;
		font-family: var(--font-display);
		font-style: italic;
		color: var(--sub-color);
	}

	.card-header {
		display: flex;
		align-items: center;
		justify-content: space-between;
		min-height: 1.4rem;
	}

	.status-pill {
		font-family: var(--font-mono);
		font-size: 0.65rem;
		letter-spacing: 0.06em;
		text-transform: uppercase;
		color: var(--sub-color);
		border: 1px solid var(--sub-color);
		border-radius: 999px;
		padding: 0.2rem 0.6rem;
	}

	.status-pill.status-known {
		color: var(--main-color);
		border-color: var(--main-color);
	}

	.status-pill.status-learning {
		color: var(--label-tense);
		border-color: var(--label-tense);
	}

	.combo {
		font-family: var(--font-mono);
		font-size: 0.7rem;
		letter-spacing: 0.04em;
		text-transform: uppercase;
		color: var(--main-color);
		animation: combo-pop 0.35s ease;
	}

	@keyframes combo-pop {
		from {
			transform: scale(1.3);
			opacity: 0;
		}
		to {
			transform: scale(1);
			opacity: 1;
		}
	}

	form {
		display: flex;
		flex-direction: column;
		gap: 1.1rem;
	}

	.sentence {
		margin: 0;
		font-family: var(--font-body);
		font-size: 1.3rem;
		line-height: 1.9;
		text-align: center;
	}

	.prompt-lemma {
		margin: 0;
		font-family: var(--font-display);
		font-style: italic;
		font-size: 1.6rem;
		text-align: center;
		color: var(--text-color);
	}

	.options {
		display: grid;
		grid-template-columns: repeat(2, 1fr);
		gap: 0.6rem;
	}

	.option-button {
		font-family: var(--font-body);
		font-size: 1rem;
		color: var(--text-color);
		background: var(--bg-color);
		border: 1px solid var(--sub-color);
		border-radius: 0.5rem;
		padding: 0.7rem 0.9rem;
		cursor: pointer;
		text-align: center;
	}

	.option-button:hover:not(:disabled) {
		border-color: var(--main-color);
	}

	.option-button:disabled {
		cursor: default;
	}

	.option-button.correct-option {
		border-color: var(--main-color);
		color: var(--main-color);
	}

	.option-button.wrong-option {
		border-color: var(--error-color);
		color: var(--error-color);
	}

	.blank {
		display: inline-block;
	}

	.sentence input {
		font-family: var(--font-body);
		font-size: 1.3rem;
		color: var(--text-color);
		background: none;
		border: none;
		border-bottom: 2px solid var(--main-color);
		padding: 0 0.3rem;
		width: 10rem;
		max-width: 40vw;
		text-align: center;
	}

	.sentence input:focus {
		outline: none;
		border-bottom-color: var(--caret-color);
	}

	.revealed {
		font-weight: 600;
		color: var(--main-color);
		border-bottom: 2px solid var(--main-color);
		padding: 0 0.2rem;
	}

	.revealed.wrong {
		color: var(--error-color);
		border-bottom-color: var(--error-color);
	}

	.hint {
		margin: 0;
		text-align: center;
		font-family: var(--font-mono);
		font-size: 0.8rem;
		color: var(--sub-color);
	}

	.hint.wrong {
		color: var(--error-color);
	}

	.error {
		margin: 0;
		text-align: center;
		font-family: var(--font-body);
		font-size: 0.85rem;
		color: var(--error-color);
	}

	.actions {
		display: flex;
		align-items: center;
		justify-content: center;
		gap: 0.75rem;
	}

	.action-button {
		align-self: center;
		font-family: var(--font-mono);
		font-size: 0.75rem;
		letter-spacing: 0.04em;
		text-transform: uppercase;
		color: var(--bg-color);
		background: var(--main-color);
		border: 1px solid var(--main-color);
		border-radius: 4px;
		padding: 0.55rem 1.5rem;
		cursor: pointer;
		text-decoration: none;
	}

	.action-button:disabled {
		background: none;
		color: var(--sub-color);
		border-color: var(--sub-color);
		cursor: not-allowed;
	}

	.action-button.give-up {
		background: none;
		color: var(--error-color);
		border-color: var(--error-color);
	}

	.action-button.give-up:hover:not(:disabled) {
		background: var(--error-color);
		color: var(--bg-color);
	}

	.action-button.give-up:disabled {
		background: none;
		color: var(--sub-color);
		border-color: var(--sub-color);
	}

	.recap-card {
		text-align: center;
		align-items: center;
	}

	.recap-title {
		margin: 0;
		font-family: var(--font-display);
		font-size: 1.4rem;
		color: var(--text-color);
	}

	.recap-stats {
		display: flex;
		gap: 1.75rem;
	}

	.stat {
		display: flex;
		flex-direction: column;
		align-items: center;
		gap: 0.2rem;
	}

	.stat-value {
		font-family: var(--font-display);
		font-size: 1.5rem;
		color: var(--main-color);
	}

	.stat-label {
		font-family: var(--font-mono);
		font-size: 0.6rem;
		letter-spacing: 0.06em;
		text-transform: uppercase;
		color: var(--sub-color);
	}

	.leveled-up {
		width: 100%;
		display: flex;
		flex-direction: column;
		gap: 0.6rem;
		padding-top: 1rem;
		border-top: 1px solid var(--sub-color);
	}

	.leveled-up-title {
		margin: 0;
		font-family: var(--font-mono);
		font-size: 0.65rem;
		letter-spacing: 0.06em;
		text-transform: uppercase;
		color: var(--sub-color);
	}

	.leveled-up ul {
		list-style: none;
		margin: 0;
		padding: 0;
		display: flex;
		flex-direction: column;
		gap: 0.5rem;
	}

	.leveled-up li {
		display: flex;
		align-items: center;
		justify-content: center;
		gap: 0.4rem;
		font-family: var(--font-body);
		font-size: 0.9rem;
	}

	.lemma {
		font-style: italic;
		color: var(--text-color);
	}

	.arrow {
		color: var(--sub-color);
	}
</style>
