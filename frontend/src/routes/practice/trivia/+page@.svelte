<script lang="ts">
	import { onMount, tick, untrack } from 'svelte';
	import { deserialize } from '$app/forms';
	import { goto } from '$app/navigation';
	import { m } from '$lib/paraglide/messages.js';
	import { captureAnalytics } from '$lib/analytics';
	import ExitControl from '$lib/ExitControl.svelte';
	import RunTiles, { type TriviaOutcome } from '$lib/practice/RunTiles.svelte';
	import Strikes from '$lib/practice/Strikes.svelte';
	import ClueReached from '$lib/practice/ClueReached.svelte';
	import {
		ANSWER_WINDOW_MS,
		advanceTriviaClock,
		buzz as startBuzz,
		clampWpm,
		DEFAULT_WPM,
		initialTriviaClock,
		sentenceIndex,
		type TriviaClock
	} from '$lib/triviaTiming';
	import type { TriviaRun } from '$lib/gen/trivia/v1/trivia_pb';
	import type { PageData } from './$types';

	let { data }: { data: PageData } = $props();
	let run = $state<TriviaRun>(untrack(() => data.run));
	let clock = $state<TriviaClock>(initialTriviaClock(untrack(() => data.run.question?.clues ?? [])));
	let wpm = $state(DEFAULT_WPM);
	let answer = $state('');
	let activeMs = $state(0);
	let submitting = $state(false);
	let error = $state(false);
	let triggered = $state(false);
	let retryKind = $state<'answer' | 'timeout' | 'no_buzz'>('answer');
	let answerInput = $state<HTMLInputElement>();
	let announcement = $state(m.triviaLiveClue({ clue: 1 }));

	const question = $derived(run.question);
	const resolution = $derived(run.resolution);
	const recap = $derived(run.recap);
	const history = $derived((run.history ?? []) as TriviaOutcome[]);
	const storageKey = $derived(question ? `trivia:${run.runId}:${question.itemId}` : '');

	// One flat word list across all clues -- the paragraph is a single text
	// flow, not per-clue blocks.
	function wordsOf(clues: string[]): string[] {
		return clues.flatMap((c) => c.trim().split(/\s+/).filter(Boolean));
	}
	const questionWords = $derived(question ? wordsOf(question.clues) : []);
	const visibleWords = $derived(questionWords.slice(0, clock.revealedWords));
	const resolvedWords = $derived(resolution ? wordsOf(resolution.clues) : []);

	function readRun(result: ReturnType<typeof deserialize>): TriviaRun | undefined {
		if (result.type !== 'success') return undefined;
		return (result.data as { run?: TriviaRun } | undefined)?.run;
	}

	function resetQuestion(next: TriviaRun) {
		run = next;
		clock = initialTriviaClock(next.question?.clues ?? []);
		answer = '';
		activeMs = 0;
		error = false;
		triggered = false;
		announcement = m.triviaLiveClue({ clue: 1 });
	}

	async function post(action: string, form: FormData) {
		const response = await fetch(`/practice/trivia?/${action}`, { method: 'POST', body: form });
		return deserialize(await response.text());
	}

	async function submit(kind: 'answer' | 'timeout' | 'no_buzz') {
		if (!question || submitting || (kind === 'answer' && answer.trim() === '')) return;
		submitting = true;
		error = false;
		retryKind = kind;
		const form = new FormData();
		form.set('runId', run.runId);
		form.set('itemId', question.itemId);
		form.set('responseKind', kind);
		form.set('answer', kind === 'answer' ? answer : '');
		form.set('sentenceIndex', String(sentenceIndex(clock)));
		form.set('revealedWordOffset', String(clock.revealedWords));
		form.set('responseMs', String(Math.round(activeMs)));
		form.set('wpm', String(wpm));
		try {
			const next = readRun(await post('submit', form));
			if (!next) {
				error = true;
				return;
			}
			if (storageKey) sessionStorage.removeItem(storageKey);
			run = next;
			announcement = next.recap
				? m.triviaRecapTitle()
				: next.resolution?.result === 'correct'
					? m.triviaCorrect()
					: next.resolution?.result === 'no_buzz'
						? m.triviaPassed()
						: m.triviaIncorrect();
		} catch {
			error = true;
		} finally {
			submitting = false;
		}
	}

	function buzz() {
		if (!question || clock.phase === 'answer' || submitting) return;
		clock = startBuzz(clock);
		captureAnalytics('trivia question buzzed', {
			language: run.language,
			sentence_index: sentenceIndex(clock),
			revealed_word_fraction: clock.totalWords ? clock.revealedWords / clock.totalWords : 0,
			wpm_band: wpm < 160 ? '120-159' : wpm < 220 ? '160-219' : '220-300',
			difficulty_tier: run.difficultyTier
		});
		announcement = m.triviaAnswerTime({ seconds: 10 });
		void tick().then(() => answerInput?.focus());
	}

	async function nextQuestion() {
		if (submitting) return;
		submitting = true;
		const form = new FormData();
		form.set('runId', run.runId);
		try {
			const next = readRun(await post('open', form));
			if (next) resetQuestion(next);
			else error = true;
		} catch {
			error = true;
		} finally {
			submitting = false;
		}
	}

	function handleKeydown(event: KeyboardEvent) {
		if (event.code === 'Space' && clock.phase !== 'answer' && question) {
			event.preventDefault();
			buzz();
			return;
		}
		if (event.key === 'Enter' && clock.phase === 'answer' && document.activeElement === answerInput) {
			event.preventDefault();
			void submit('answer');
			return;
		}
		if (event.key === 'Enter' && resolution && document.activeElement?.tagName !== 'INPUT') {
			event.preventDefault();
			void nextQuestion();
		}
	}

	onMount(() => {
		wpm = clampWpm(Number(localStorage.getItem('trivia:wpm') ?? DEFAULT_WPM));
		if (storageKey) {
			try {
				const saved = JSON.parse(sessionStorage.getItem(storageKey) ?? 'null') as {
					clock: TriviaClock;
					answer: string;
					activeMs: number;
				} | null;
				if (saved && Number.isFinite(saved.clock?.totalWords)) {
					clock = saved.clock;
					answer = saved.answer;
					activeMs = saved.activeMs;
					if (clock.phase === 'answer') void tick().then(() => answerInput?.focus());
				}
			} catch {
				/* Ignore stale local state. */
			}
		}
		let previous = performance.now();
		const timer = window.setInterval(() => {
			const now = performance.now();
			const elapsed = now - previous;
			previous = now;
			if (!question || resolution || recap || submitting || error || triggered || document.visibilityState !== 'visible')
				return;
			activeMs += elapsed;
			let event;
			[clock, event] = advanceTriviaClock(clock, elapsed, wpm, true);
			if (event === 'reveal') announcement = m.triviaLiveClue({ clue: sentenceIndex(clock) });
			if (event === 'timeout' || event === 'no_buzz') {
				triggered = true;
				void submit(event);
			}
			if (storageKey) sessionStorage.setItem(storageKey, JSON.stringify({ clock, answer, activeMs }));
		}, 100);
		const persistAnswer = () => {
			if (storageKey) sessionStorage.setItem(storageKey, JSON.stringify({ clock, answer, activeMs }));
		};
		window.addEventListener('pagehide', persistAnswer);
		return () => {
			clearInterval(timer);
			window.removeEventListener('pagehide', persistAnswer);
		};
	});

	// Once a run finishes, its recap lives at its own route (shared sidebar) --
	// this full-screen runner has nothing left to show.
	$effect(() => {
		if (recap) void goto(`/practice/trivia/${run.runId}`, { replaceState: true });
	});

	function setWpm(value: number) {
		wpm = clampWpm(value);
		localStorage.setItem('trivia:wpm', String(wpm));
	}

	async function saveWord() {
		if (!resolution || submitting || resolution.saved) return;
		submitting = true;
		error = false;
		const form = new FormData();
		form.set('runId', run.runId);
		form.set('itemId', resolution.itemId);
		try {
			const result = await post('save', form);
			if (result.type === 'success') resolution.saved = true;
			else error = true;
		} catch {
			error = true;
		} finally {
			submitting = false;
		}
	}

	async function exitGame() {
		if (run.status === 'active') {
			const form = new FormData();
			form.set('runId', run.runId);
			await post('abandon', form).catch(() => undefined);
		}
		await goto('/practice');
	}

	// Best-effort: strip a leading Spanish article from the dictionary answer
	// ("el girasol" -> "girasol") and find that word in the example sentence
	// to underline it -- there is no backend-provided token position, so a
	// case-insensitive, accent-insensitive prefix match is what we have.
	function stripArticle(value: string): string {
		return value.replace(/^(el|la|los|las|un|una)\s+/i, '');
	}
	function foldAccents(value: string): string {
		return value.normalize('NFD').replace(/[̀-ͯ]/g, '');
	}
	const exampleLemmaIndex = $derived.by(() => {
		if (!resolution?.exampleEs) return -1;
		const target = foldAccents(stripArticle(resolution.answerEs)).toLowerCase();
		if (!target) return -1;
		const exampleWords = resolution.exampleEs.split(/\s+/);
		return exampleWords.findIndex((w) => foldAccents(w.replace(/[.,;:!?]/g, '')).toLowerCase().startsWith(target.slice(0, Math.max(4, target.length - 2))));
	});
	const exampleEsWords = $derived(resolution?.exampleEs.split(/\s+/) ?? []);

	const MATCH_GLYPH: Record<string, string> = { exact: '=', fuzzy: '≈', translation: '⇄' };

	function markColor(result: string | undefined): string {
		if (result === 'correct') return 'var(--label-number)';
		if (result === 'no_buzz') return 'var(--sub-color)';
		return 'var(--error-color)';
	}
	function markGlyph(result: string | undefined): string {
		if (result === 'correct') return '✓';
		if (result === 'no_buzz') return '–';
		return '✕';
	}

	const answerFraction = $derived(clock.answerMs / ANSWER_WINDOW_MS);
	const answerSeconds = $derived(Math.ceil(clock.answerMs / 1000));
	const ringColor = $derived(clock.answerMs < 3000 ? 'var(--error-color)' : 'var(--main-color)');
	const ringStyle = $derived(
		`background: conic-gradient(${ringColor} ${answerFraction * 360}deg, color-mix(in srgb, var(--sub-color) 25%, var(--bg-color)) ${answerFraction * 360}deg 360deg)`
	);
</script>

<svelte:window onkeydown={handleKeydown} />
<svelte:head><title>{m.triviaModeTitle()}</title></svelte:head>

<main class="runner">
	<header>
		<span class="score"><span class="solved">{run.solvedCount}</span><span class="best">▲{run.personalBest}</span></span>
		<span class="tiles"><RunTiles {history} showCurrent={!resolution} height="14px" gap="3px" /></span>
		<Strikes remaining={run.strikesRemaining} />
		<ExitControl label="✕" ariaLabel={m.triviaExit()} onclick={exitGame} bare />
	</header>

	<p class="sr-only" aria-live="polite">{announcement}</p>

	{#if question}
		<div class="body">
			<div class="meter">
				<div class="fill" style={`height:${clock.totalWords ? (clock.revealedWords / clock.totalWords) * 100 : 0}%`}></div>
				{#each clock.sentenceEnds.slice(0, 3) as end (end)}
					<i class="notch" style={`top:${clock.totalWords ? (end / clock.totalWords) * 100 : 0}%`}></i>
				{/each}
			</div>

			<div class="center">
				<p class="paragraph">{visibleWords.join(' ')}</p>
				<label class="speed"
					>{wpm} WPM
					<input
						aria-label="Reading speed"
						type="range"
						min="120"
						max="300"
						step="10"
						value={wpm}
						oninput={(event) => setWpm(Number(event.currentTarget.value))}
					/></label
				>
				{#if clock.phase === 'answer'}
					<form class="answer-form" onsubmit={(event) => { event.preventDefault(); void submit('answer'); }}>
						<input
							id="trivia-answer"
							bind:this={answerInput}
							bind:value={answer}
							autocomplete="off"
							maxlength="120"
							placeholder="…"
							aria-label={m.triviaAnswerLabel()}
						/>
						<kbd>↵</kbd>
					</form>
				{/if}
				{#if error}
					<div class="error" role="alert">
						<p>{m.triviaRetry()}</p>
						<button type="button" onclick={() => submit(retryKind)}>{m.triviaContinue()}</button>
					</div>
				{/if}
			</div>

			<div class="action">
				{#if clock.phase === 'answer'}
					<div class="ring" style={ringStyle} role="timer" aria-label={m.triviaAnswerTime({ seconds: answerSeconds })}>
						<span class="ring-inner">{answerSeconds}</span>
					</div>
				{:else}
					<button class="round buzz" type="button" onclick={buzz} aria-label={m.triviaBuzz()}>␣</button>
				{/if}
			</div>
		</div>
	{:else if resolution}
		<div class="body resolved">
			<div class="meter"><div class="fill full"></div></div>

			<div class="center">
				<p class="paragraph">
					{#each resolvedWords as word, i (i)}{#if i === resolution.revealedWordOffset}<span class="caret" aria-hidden="true"></span>{/if}<span
							class:solved={i < resolution.revealedWordOffset}
							class:unread={i >= resolution.revealedWordOffset}>{word}</span
						>{' '}{/each}
				</p>

				<div class="answer-line">
					<span class="mark" style={`color:${markColor(resolution.result)}`}>{markGlyph(resolution.result)}</span>
					<span class="answer-es" style={`color:${markColor(resolution.result)}`}>{resolution.answerEs}</span>
					<span class="answer-en">{resolution.answerEn}</span>
					<span class="right">
						<ClueReached sentenceIndex={resolution.sentenceIndex} />
						<span class="match">{MATCH_GLYPH[resolution.matchType] ?? ''}</span>
					</span>
				</div>

				<div class="example-line">
					<div class="example">
						<p class="example-es">
							{#each exampleEsWords as word, i (i)}{#if i === exampleLemmaIndex}<u>{word}</u>{:else}{word}{/if}{' '}{/each}
						</p>
						<p class="example-en">{resolution.exampleEn}</p>
						{#if resolution.usageNote}<p class="usage-note">{resolution.usageNote}</p>{/if}
					</div>
					<div class="example-actions">
						<button
							class="save"
							class:saved={resolution.saved}
							type="button"
							onclick={saveWord}
							disabled={submitting || resolution.saved}
							aria-label={resolution.saved ? m.triviaWordSaved() : m.triviaSaveWord()}
						>
							{resolution.saved ? '✓' : '+'}
						</button>
					</div>
				</div>
				{#if error}<div class="error" role="alert"><p>{m.triviaRetry()}</p></div>{/if}
			</div>

			<div class="action">
				<button class="round dashed" type="button" onclick={nextQuestion} disabled={submitting} aria-label={m.triviaContinue()}>▶</button>
			</div>
		</div>
	{/if}
</main>

<style>
	:global(body) {
		overflow-x: hidden;
	}

	.runner {
		display: flex;
		min-height: 100vh;
		flex-direction: column;
	}

	header {
		display: flex;
		align-items: center;
		gap: 1.25rem;
		padding: 1.25rem 1.75rem;
		border-bottom: 1px solid color-mix(in srgb, var(--sub-color) 30%, transparent);
	}

	.score {
		display: flex;
		align-items: baseline;
		gap: 0.625rem;
		flex: none;
	}

	.solved {
		font-family: var(--font-display);
		font-size: 1.875rem;
		line-height: 1;
	}

	.best {
		font-family: var(--font-mono);
		font-size: 0.6875rem;
		font-weight: 600;
		color: var(--sub-color);
	}

	.tiles {
		flex: 1;
		min-width: 0;
	}

	.body {
		display: grid;
		grid-template-columns: 4px minmax(0, 1fr) 88px;
		flex: 1;
		gap: 1.75rem;
		padding: 2.5rem 2.25rem 2rem 2.5rem;
	}

	.meter {
		position: relative;
		border-radius: 2px;
		background: color-mix(in srgb, var(--sub-color) 25%, var(--bg-color));
	}

	.fill {
		position: absolute;
		top: 0;
		left: 0;
		right: 0;
		border-radius: 2px;
		background: var(--main-color);
	}

	.fill.full {
		height: 100%;
	}

	.notch {
		position: absolute;
		left: -4px;
		width: 12px;
		height: 1.5px;
		background: var(--sub-color);
	}

	.center {
		display: flex;
		min-height: 0;
		flex-direction: column;
		gap: 1.5rem;
	}

	.paragraph {
		margin: 0;
		flex: 1;
		font-size: 1.5rem;
		line-height: 1.6;
		text-wrap: pretty;
	}

	.paragraph .unread {
		color: var(--sub-color);
	}

	.caret {
		display: inline-block;
		width: 3px;
		height: 1.05em;
		margin: 0 0.26em 0 -0.1em;
		background: var(--main-color);
		vertical-align: -0.18em;
	}

	.speed {
		display: flex;
		align-items: center;
		gap: 0.5rem;
		align-self: flex-start;
		font-family: var(--font-mono);
		font-size: 0.6875rem;
		color: var(--sub-color);
	}

	.speed input {
		width: 6rem;
		accent-color: var(--main-color);
	}

	.answer-form {
		display: flex;
		align-items: flex-end;
		gap: 0.75rem;
	}

	.answer-form input {
		flex: 1;
		border: 0;
		border-bottom: 2px solid var(--main-color);
		background: transparent;
		padding: 0.5rem 0;
		font-family: var(--font-display);
		font-size: 1.75rem;
		color: var(--text-color);
		outline: none;
	}

	.answer-form kbd {
		padding: 1px 5px;
		margin-bottom: 0.625rem;
		border: 1px solid var(--sub-color);
		border-radius: 3px;
		font-family: var(--font-mono);
		font-size: 0.625rem;
		color: color-mix(in srgb, var(--sub-color) 80%, var(--bg-color));
	}

	.answer-line {
		display: flex;
		align-items: center;
		gap: 1.125rem;
		padding-top: 1.375rem;
		border-top: 1px solid color-mix(in srgb, var(--sub-color) 30%, transparent);
	}

	.mark {
		font-family: var(--font-mono);
		font-size: 1.25rem;
		font-weight: 600;
	}

	.answer-es {
		font-family: var(--font-display);
		font-size: 2rem;
	}

	.answer-en {
		font-family: var(--font-body);
		font-style: italic;
		font-size: 1.0625rem;
		color: var(--sub-color);
	}

	.right {
		display: flex;
		align-items: center;
		gap: 0.75rem;
		margin-left: auto;
	}

	.match {
		font-family: var(--font-mono);
		font-size: 0.875rem;
		font-weight: 600;
		color: var(--sub-color);
	}

	.example-line {
		display: grid;
		grid-template-columns: minmax(0, 1fr) auto;
		gap: 1.5rem;
		align-items: start;
	}

	.example-es {
		margin: 0;
		font-family: var(--font-body);
		font-style: italic;
		font-size: 1.125rem;
	}

	.example-es u {
		text-decoration-color: var(--label-number);
		text-underline-offset: 4px;
	}

	.example-en {
		margin: 0.25rem 0 0;
		font-size: 0.9375rem;
		color: var(--sub-color);
	}

	.usage-note {
		margin: 0.375rem 0 0;
		font-family: var(--font-mono);
		font-size: 0.75rem;
		color: var(--sub-color);
	}

	.example-actions {
		display: flex;
		align-items: center;
	}

	.save {
		display: grid;
		width: 32px;
		height: 32px;
		place-items: center;
		border: 1px solid var(--main-color);
		border-radius: 3px;
		background: transparent;
		color: var(--main-color);
		font-family: var(--font-mono);
		font-size: 0.9375rem;
		font-weight: 600;
		cursor: pointer;
	}

	.save.saved {
		background: var(--main-color);
		color: var(--bg-color);
	}

	.save:disabled {
		cursor: default;
	}

	.action {
		display: flex;
		align-items: flex-end;
		justify-content: center;
		padding-bottom: 0.25rem;
	}

	.round {
		display: grid;
		width: 76px;
		height: 76px;
		flex: none;
		place-items: center;
		border-radius: 50%;
		font-size: 1.125rem;
		cursor: pointer;
	}

	.round.buzz {
		border: 0;
		background: var(--main-color);
		color: var(--bg-color);
		font-family: var(--font-mono);
		font-weight: 600;
	}

	.round.buzz:active {
		transform: scale(0.96);
	}

	.round.dashed {
		border: 1.5px dashed var(--main-color);
		background: transparent;
		color: var(--main-color);
	}

	.round.dashed:hover {
		border-style: solid;
		background: color-mix(in srgb, var(--main-color) 7%, transparent);
	}

	.ring {
		display: grid;
		width: 76px;
		height: 76px;
		flex: none;
		place-items: center;
		border-radius: 50%;
	}

	.ring-inner {
		display: grid;
		width: 62px;
		height: 62px;
		place-items: center;
		border-radius: 50%;
		background: var(--bg-color);
		font-family: var(--font-display);
		font-size: 1.625rem;
	}

	.error {
		padding: 0.75rem 0;
		color: var(--error-color);
	}

	.error p {
		margin: 0 0 0.5rem;
	}

	.error button {
		padding: 0.4rem 0.7rem;
		border: 1px solid currentColor;
		border-radius: 4px;
		background: none;
		color: inherit;
		font: 0.7rem var(--font-mono);
		cursor: pointer;
	}

	.sr-only {
		position: absolute;
		width: 1px;
		height: 1px;
		padding: 0;
		margin: -1px;
		overflow: hidden;
		clip: rect(0, 0, 0, 0);
		white-space: nowrap;
		border: 0;
	}

	@media (max-width: 650px) {
		.body {
			grid-template-columns: 4px minmax(0, 1fr);
			grid-template-areas: 'meter center' 'action action';
		}

		.meter {
			grid-area: meter;
		}
		.center {
			grid-area: center;
		}
		.action {
			grid-area: action;
			justify-content: center;
			padding-top: 1rem;
		}

		.round,
		.ring {
			width: 64px;
			height: 64px;
		}
		.ring-inner {
			width: 52px;
			height: 52px;
		}

		.example-line {
			grid-template-columns: 1fr;
			gap: 0.75rem;
		}
	}
</style>
