<script lang="ts">
	import { onDestroy, onMount, tick, untrack } from 'svelte';
	import { deserialize } from '$app/forms';
	import Button from '$lib/ui/Button.svelte';
	import ExitControl from '$lib/ExitControl.svelte';
	import SessionArc, { type ArcItem } from '$lib/SessionArc.svelte';
	import VocabWord from '$lib/VocabWord.svelte';
	import StormWordSheet from '$lib/practice/StormWordSheet.svelte';
	import type { GetWordDetailResponse } from '$lib/gen/vocab/v1/vocab_pb';
	import {
		fxPill,
		fxStreak,
		fxWrongTarget,
		reducedMotion,
		setSoundOn,
		sfx,
		unlockAudio
	} from '$lib/practice/rewardFx';
	import { readSoundPref, writeSoundPref } from '$lib/practice/soundPref';
	import {
		COMBO_LEVELS,
		STORM_MALUS,
		STORM_SECONDS,
		comboBonus,
		comboProgress,
		displayGloss,
		formatClock,
		gradeAnswer,
		type StormResult,
		type StormScores,
		stormLanguages,
		type StormWord
	} from '$lib/practice/storm';
	import {
		levelRank,
		loadLevel,
		saveLevel,
		updateLevel,
		type LevelEstimate
	} from '$lib/practice/stormLevel';
	import { languageEndonym } from '$lib/languages';
	import { m } from '$lib/paraglide/messages.js';
	import { APP_NAME } from '$lib/brand';
	import type { PageData } from './$types';

	// Word Storm: a lichess-Puzzle-Storm-style vocab sprint. The server picks
	// the whole run up front (common → rare); this page grades, keeps the
	// clock and posts the results once when time runs out. Exit/Esc mid-run
	// abandons it unrecorded. Finishing records each answer as (weak) evidence.

	let { data }: { data: PageData } = $props();

	type Phase = 'intro' | 'playing' | 'over';
	type Flash = { text: string; good: boolean; id: number };

	let phase = $state<Phase>('intro');
	let starting = $state(false);
	let startError = $state(false);
	let runId = '';
	let words = $state<StormWord[]>([]);
	let index = $state(0);
	let answer = $state('');
	let streak = $state(0);
	let bestStreak = $state(0);
	let results = $state<StormResult[]>([]);
	let flash = $state<Flash | null>(null);

	// Recap word sheet. `finished` flips once FinishStorm has recorded the run,
	// which is the earliest the mastery column can include this run's evidence.
	let finished = $state(false);
	let selected = $state<number | null>(null);
	let opener: HTMLElement | null = null;
	let details = $state<Record<string, GetWordDetailResponse | 'loading' | 'error'>>({});
	let clockHit = $state(false);
	// Highscores as last known, and as they stood before the run just played.
	// data.highscores only seeds these; finish() keeps them current.
	let highscores = $state<StormScores>(untrack(() => ({ ...data.highscores })));
	let before = $state<StormScores>(untrack(() => ({ ...data.highscores })));

	// A language switch reloads the load function; keep the shown scores in step
	// while no run is in flight.
	$effect(() => {
		const scores = { ...data.highscores };
		untrack(() => {
			if (phase !== 'intro') return;
			highscores = scores;
			before = { ...scores };
		});
	});

	// Clock (lichess puz/clock): remaining = budget − (now − startAt); bonuses
	// and the malus move the budget. startAt stays 0 until the first key.
	let budgetMs = $state(STORM_SECONDS * 1000);
	let startAt = $state(0);
	let now = $state(0);
	let wordShownAt = 0;
	let frame = 0;
	let overAt = 0;

	const running = $derived(phase === 'playing' && startAt > 0);
	const remaining = $derived(
		running ? Math.max(0, (budgetMs - (now - startAt)) / 1000) : budgetMs / 1000
	);
	const word = $derived(words[index]);
	const score = $derived(results.filter((r) => r.ok).length);
	const missed = $derived(results.filter((r) => !r.ok));
	const accuracy = $derived(
		results.length ? `${Math.round((score / results.length) * 100)}%` : '—'
	);
	const last = $derived(results.at(-1));
	const streakBars = $derived(
		Array.from({ length: Math.min(bestStreak, 6) }, (_, i) => 6 + i * 3)
	);
	const headerArc = $derived(results.slice(-40));
	const runArc = $derived<ArcItem[]>(
		results.map((r) => ({ section: 'storm', completed: true, outcome: r.ok ? 'correct' : 'wrong' }))
	);
	// Missed first, then correct newest-first.
	const ledger = $derived([
		...missed,
		...results.filter((r) => r.ok).reverse()
	]);

	const scoreBoxes = $derived<{ key: keyof StormScores; label: string }[]>([
		{ key: 'allTime', label: m.stormAllTime() },
		{ key: 'month', label: m.stormThisMonth() },
		{ key: 'week', label: m.stormThisWeek() },
		{ key: 'today', label: m.stormToday() }
	]);

	let soundOn = $state(true);
	onMount(() => {
		soundOn = readSoundPref();
		setSoundOn(soundOn);
	});
	function toggleSound() {
		soundOn = !soundOn;
		writeSoundPref(soundOn);
		setSoundOn(soundOn);
		if (soundOn) unlockAudio();
	}

	// The learner's level lives on this device (localStorage), one per language.
	// It places the next run's plateau and is updated from every finished run;
	// with none stored the server climbs past any level and the run finds it.
	let level = $state<LevelEstimate | null>(null);
	let storageReady = $state(false);
	onMount(() => {
		storageReady = true;
	});
	$effect(() => {
		const language = data.language;
		if (storageReady) level = loadLevel(language);
	});

	let inputEl: HTMLInputElement | undefined = $state();
	let cardEl: HTMLElement | undefined = $state();
	let scoreEl: HTMLElement | undefined = $state();
	let streakEl: HTMLElement | undefined = $state();
	let flashEl: HTMLElement | undefined = $state();
	let pillEl: HTMLElement | undefined = $state();

	async function postAction(action: string, formData: FormData): Promise<Record<string, unknown>> {
		const response = await fetch(`?/${action}`, { method: 'POST', body: formData });
		const result = deserialize(await response.text());
		if (result.type !== 'success') throw new Error(`${action}: ${result.type}`);
		return (result.data ?? {}) as Record<string, unknown>;
	}

	async function start() {
		if (starting) return;
		unlockAudio();
		starting = true;
		startError = false;
		try {
			const body = new FormData();
			body.set('language', data.language);
			if (level) body.set('levelRank', String(levelRank(level)));
			const res = await postAction('start', body);
			runId = String(res.runId);
			words = res.words as StormWord[];
		} catch {
			startError = true;
			return;
		} finally {
			starting = false;
		}
		if (words.length === 0) {
			startError = true;
			return;
		}
		index = 0;
		answer = '';
		streak = 0;
		bestStreak = 0;
		results = [];
		flash = null;
		finished = false;
		selected = null;
		details = {};
		budgetMs = STORM_SECONDS * 1000;
		startAt = 0;
		before = { ...highscores };
		phase = 'playing';
		wordShownAt = performance.now();
		await tick();
		inputEl?.focus();
	}

	function startClock() {
		if (startAt) return;
		startAt = now = performance.now();
		frame = requestAnimationFrame(loop);
	}

	function loop(t: number) {
		now = t;
		if (phase !== 'playing') return;
		if (budgetMs - (now - startAt) <= 0) {
			void finish();
			return;
		}
		frame = requestAnimationFrame(loop);
	}

	function stopClock() {
		// onDestroy also runs during SSR, where there is no rAF.
		if (frame) cancelAnimationFrame(frame);
		frame = 0;
	}
	onDestroy(stopClock);

	function showFlash(seconds: number) {
		flash = { text: seconds > 0 ? `+${seconds}s` : `−${-seconds}s`, good: seconds > 0, id: Date.now() };
		void tick().then(() =>
			flashEl?.animate(
				reducedMotion()
					? [{ opacity: 1 }, { opacity: 1, offset: 0.7 }, { opacity: 0 }]
					: [
							{ opacity: 0, transform: 'translateY(6px)' },
							{ opacity: 1, transform: 'none', offset: 0.15 },
							{ opacity: 1, offset: 0.7 },
							{ opacity: 0, transform: 'translateY(-4px)' }
						],
				{ duration: 1300, easing: 'ease-out', fill: 'forwards' }
			)
		);
	}

	let clockHitTimer: ReturnType<typeof setTimeout> | undefined;

	async function submit(skip: boolean) {
		if (phase !== 'playing' || !word) return;
		const attempt = skip ? '' : answer.trim();
		if (!skip && attempt === '') return;
		startClock();
		const ok = !skip && gradeAnswer(attempt, word.senses);
		const at = performance.now();
		results.push({
			lemma: word.lemma,
			userWordId: word.userWordId,
			rank: word.rank,
			senses: word.senses,
			ok,
			attempt,
			ms: Math.round(at - wordShownAt)
		});
		if (ok) {
			streak += 1;
			bestStreak = Math.max(bestStreak, streak);
			const bonus = comboBonus(streak);
			sfx.correct(Math.min(streak, 6));
			if (bonus) {
				budgetMs += bonus * 1000;
				sfx.section();
				showFlash(bonus);
			}
		} else {
			streak = 0;
			budgetMs -= STORM_MALUS * 1000;
			sfx.wrong();
			showFlash(-STORM_MALUS);
			clockHit = true;
			clearTimeout(clockHitTimer);
			clockHitTimer = setTimeout(() => (clockHit = false), 700);
		}
		answer = '';
		index += 1;
		wordShownAt = at;
		await tick();
		fxPill(pillEl, ok);
		if (ok) {
			fxStreak(streakEl, null);
			if (!reducedMotion())
				scoreEl?.animate([{ transform: 'translateY(-4px)' }, { transform: 'none' }], {
					duration: 240,
					easing: 'ease-out'
				});
		} else {
			fxWrongTarget(cardEl);
		}
		if (budgetMs - (performance.now() - startAt) <= 0 || index >= words.length) {
			void finish();
			return;
		}
		inputEl?.focus();
	}

	async function finish() {
		if (phase !== 'playing') return;
		stopClock();
		now = performance.now();
		phase = 'over';
		overAt = now;
		sfx.complete();
		// Fold the run into the stored level first, so it counts even if the
		// network post below fails.
		if (results.length > 0) {
			level = updateLevel(level, results);
			saveLevel(data.language, level);
		}
		const body = new FormData();
		body.set('runId', runId);
		body.set(
			'results',
			JSON.stringify(results.map(({ lemma, ok, attempt, ms }) => ({ lemma, ok, attempt, ms })))
		);
		try {
			const res = await postAction('finish', body);
			before = res.previous as StormScores;
			highscores = res.highscores as StormScores;
			// Words that were unsaved when the run began are saved now: pick
			// up their ids so every answered row can open its history.
			const ids = (res.userWordIds ?? {}) as Record<string, string>;
			results = results.map((r) => ({ ...r, userWordId: ids[r.lemma] ?? r.userWordId }));
			finished = true;
		} catch {
			// Unrecorded; show the run against what we already knew.
			highscores = {
				allTime: Math.max(highscores.allTime, score),
				month: Math.max(highscores.month, score),
				week: Math.max(highscores.week, score),
				today: Math.max(highscores.today, score)
			};
		}
	}

	// Exit mid-run abandons the run unrecorded and returns to the start screen.
	function abandon() {
		stopClock();
		phase = 'intro';
		startAt = 0;
		budgetMs = STORM_SECONDS * 1000;
		results = [];
		streak = 0;
		bestStreak = 0;
	}

	function onInputKey(event: KeyboardEvent) {
		if (event.key !== 'Enter' || event.isComposing) return;
		event.preventDefault();
		void submit(event.metaKey || event.ctrlKey);
	}

	function onWindowKey(event: KeyboardEvent) {
		if (event.key !== 'Enter' || event.isComposing || event.defaultPrevented) return;
		// The word sheet owns Enter while open (it must not start a new run).
		if (selected !== null) return;
		const target = event.target as HTMLElement | null;
		if (target?.closest('button, a, input, select, textarea')) return;
		if (phase === 'playing') {
			if (event.metaKey || event.ctrlKey) {
				event.preventDefault();
				void submit(true);
			}
			return;
		}
		// A late ↵ meant for the last word shouldn't start the next run.
		if (phase === 'over' && performance.now() - overAt < 800) return;
		event.preventDefault();
		void start();
	}

	function onInput() {
		startClock();
	}

	function openSheet(i: number, event: MouseEvent) {
		opener = event.currentTarget as HTMLElement;
		selected = i;
	}

	function closeSheet() {
		selected = null;
		const row = opener;
		opener = null;
		void tick().then(() => row?.isConnected && row.focus());
	}

	// Load word detail for the sheet, once per word. Only after the run is
	// recorded; before that the history would be missing this run.
	function needDetail(ids: string[]) {
		if (!finished) return;
		for (const id of new Set(ids)) {
			if (details[id]) continue;
			details[id] = 'loading';
			const body = new FormData();
			body.set('language', data.language);
			body.set('userWordId', id);
			postAction('detail', body)
				.then((res) => {
					details[id] = res.detail as GetWordDetailResponse;
				})
				.catch(() => {
					details[id] = 'error';
				});
		}
	}

	const posByLemma = $derived(Object.fromEntries(words.map((w) => [w.lemma, w.pos])));

	function fmtMs(ms: number): string {
		return `${(ms / 1000).toFixed(1)}s`;
	}
</script>

<svelte:head>
	<title>{m.stormTitle()} · {APP_NAME}</title>
</svelte:head>

<svelte:window onkeydown={onWindowKey} />

{#snippet scoresRow(compare: boolean)}
	<div class="scores">
		{#each scoreBoxes as box (box.key)}
			{@const beat = compare && score > 0 && score > before[box.key]}
			<div class="score-box" class:beat>
				<span class="score-value">{highscores[box.key]}</span>
				<span class="score-label">{box.label}</span>
			</div>
		{/each}
	</div>
{/snippet}

<div class="screen" class:fit={phase === 'over'}>
	<header>
		<span class="header-arc" aria-hidden="true">
			{#each headerArc as r, i (i)}
				<span class="seg" class:ok={r.ok}></span>
			{/each}
		</span>
		{#if phase === 'playing'}
			<ExitControl label={m.exitLabel()} onclick={abandon} />
		{:else}
			<ExitControl label={m.exitLabel()} href="/" />
		{/if}
	</header>

	<main class="stage">
		{#if phase === 'intro'}
			<div class="column">
				<p class="hero center">{formatClock(STORM_SECONDS)}</p>
				<nav class="langs" aria-label={m.stormLanguage()}>
					{#each stormLanguages as code (code)}
						<a
							class="lang"
							class:active={code === data.language}
							href="?lang={code}"
							lang={code}
							aria-current={code === data.language ? 'true' : undefined}
							data-sveltekit-noscroll
							data-sveltekit-replacestate
						>
							{languageEndonym(code)}
						</a>
					{/each}
				</nav>
				<div class="center-row">
					<Button waiting={starting} onclick={start}>
						{m.stormStart()} <kbd>↵</kbd>
					</Button>
				</div>
				{#if startError}
					<p class="error center" role="alert">{m.stormStartError()}</p>
				{/if}
				<div class="scores-gap">{@render scoresRow(false)}</div>
			</div>
		{:else if phase === 'playing' && word}
			<div class="column">
				<div class="top-row">
					<span
						class="hero clock"
						class:idle={!running}
						class:low={running && remaining <= 10}
						class:hit={clockHit}
						role="timer"
					>
						{formatClock(remaining)}
					</span>
					{#if flash}
						{#key flash.id}
							<span class="time-flash" class:good={flash.good} bind:this={flashEl}>{flash.text}</span>
						{/key}
					{/if}
					<span class="hero solved" bind:this={scoreEl}>{score}</span>
				</div>

				<div class="streak">
					<div class="streak-label">
						<span>{m.stormStreak()}</span>
						<span class="streak-count" bind:this={streakEl}>{streak}</span>
					</div>
					<div class="track">
						<div class="fill" style={`width: ${comboProgress(streak) * 100}%`}></div>
					</div>
					<div class="levels">
						{#each COMBO_LEVELS as [at, seconds] (at)}
							<span class="level" class:reached={streak >= at}>+{seconds}s</span>
						{/each}
					</div>
				</div>

				<div class="card" bind:this={cardEl}>
					<p class="prompt" lang={data.language}>{word.lemma}</p>
					<p class="answer-line">
						<span class="blank">
							<input
								bind:this={inputEl}
								bind:value={answer}
								oninput={onInput}
								onkeydown={onInputKey}
								type="text"
								autocomplete="off"
								autocapitalize="off"
								spellcheck="false"
								aria-label={m.stormAnswerLabel()}
							/>
						</span>
					</p>
					<Button variant="secondary" class="skip" onclick={() => submit(true)}>
						<kbd>⌘↵</kbd> {m.stormSkipHint()}
					</Button>
				</div>

				<div class="outcome" aria-live="polite">
					{#if last}
						{#key results.length}
							{#if last.ok}
								<span class="outcome-pill" bind:this={pillEl}>✓ {last.lemma}</span>
								<span class="gloss-note">{displayGloss(last.senses)}</span>
							{:else}
								<span class="outcome-pill missed" bind:this={pillEl}>{m.practiceMissedPill()} {last.lemma}</span>
								<span class="gloss-strong">{displayGloss(last.senses)}</span>
								{#if last.attempt}
									<span class="attempt">{last.attempt}</span>
								{/if}
							{/if}
						{/key}
					{/if}
				</div>
			</div>
		{:else if phase === 'over'}
			<div class="column over">
				<p class="hero">{score}</p>
				{#if runArc.length}
					<SessionArc items={runArc} size="chain" variant="historical" />
				{/if}
				<div class="complete-stats">
					<span class="complete-stat">
						<span class="stat-label">{m.practiceAccuracyLabel()}</span>
						<b>{accuracy}</b>
					</span>
					<span class="complete-stat">
						<span class="stat-label">{m.practiceVideoBestStreak()}</span>
						<b>{bestStreak}</b>
					</span>
					<span class="complete-stat">
						<span class="stat-label">{m.practiceMissedPill()}</span>
						<b>{missed.length}</b>
					</span>
				</div>
				{#if ledger.length}
					<div class="ledger">
						{#each ledger as row, i (row.lemma)}
							<button type="button" class="ledger-row" onclick={(e) => openSheet(i, e)}>
								<span class="ledger-rank">#{row.rank}</span>
								<span class="ledger-word" lang={data.language}>
									<!-- No userWordId: the row opens the sheet, so the word is not a link. -->
									<VocabWord
										lemma={row.lemma}
										gloss={displayGloss(row.senses)}
										tone={row.ok ? 'right' : 'missed'}
									/>
								</span>
								<span class="ledger-time">{fmtMs(row.ms)}</span>
								<span class="ledger-go" aria-hidden="true">›</span>
							</button>
						{/each}
					</div>
				{/if}
				<div>
					<Button waiting={starting} onclick={start}>
						{m.stormPlayAgain()} <kbd>↵</kbd>
					</Button>
				</div>
				{#if startError}
					<p class="error" role="alert">{m.stormStartError()}</p>
				{/if}
				{@render scoresRow(true)}
			</div>
		{/if}
	</main>

	<footer>
		<span class="stat">
			<span class="stat-label">{m.practiceVideoBestStreak()}</span>
			<span class="streak-count">{bestStreak}</span>
			<span class="meter" aria-hidden="true">
				{#each streakBars as height, i (i)}
					<span class="bar" style={`height: ${height}px`}></span>
				{/each}
			</span>
		</span>
		<span class="stat">
			{m.practiceAccuracyLabel()}
			<span class="stat-value">{accuracy}</span>
		</span>
		<button type="button" class="sound-toggle" aria-pressed={soundOn} onclick={toggleSound}>
			{soundOn ? m.practiceSoundOn() : m.practiceSoundOff()}
		</button>
	</footer>

	{#if selected !== null && phase === 'over'}
		<StormWordSheet
			{ledger}
			index={selected}
			language={data.language}
			pos={posByLemma}
			{details}
			onindex={(next) => (selected = next)}
			onclose={closeSheet}
			onneed={needDetail}
		/>
	{/if}
</div>

<style>
	/* Shell and tokens match the video runner (routes/practice/video/[setId]). */
	.screen {
		/* No bottom bar on this page, so the recap sheet docks to the edge. */
		--app-nav-mobile-height: 0px;
		--dim: color-mix(in srgb, var(--sub-color) 35%, var(--text-color));
		--rule: color-mix(in srgb, var(--sub-color) 25%, var(--bg-color));

		display: flex;
		flex-direction: column;
		min-height: 100vh;
		background: var(--bg-color);
		color: var(--text-color);
	}

	header {
		display: flex;
		align-items: center;
		gap: 20px;
		padding: 20px 44px 16px;
	}

	.stat-label,
	.score-label,
	.streak-label,
	.level {
		font-family: var(--font-mono);
		font-size: var(--text-label-sm);
		letter-spacing: var(--tracking-label);
		text-transform: uppercase;
	}

	.header-arc {
		display: flex;
		flex: 1 1 auto;
		min-width: 0;
		gap: 3px;
		align-items: center;
	}

	.seg {
		flex: 1;
		max-width: 28px;
		height: 2px;
		border-radius: var(--radius-xs);
		background: var(--error-color);
	}

	.seg.ok {
		background: var(--success-color);
	}

	.stage {
		flex: 1;
		display: flex;
		flex-direction: column;
		justify-content: center;
		align-items: center;
		padding: 0 44px 32px;
		min-height: 0;
	}

	.column {
		width: 100%;
		max-width: 760px;
		display: flex;
		flex-direction: column;
		gap: 26px;
	}

	.column.over {
		padding-top: 12px;
	}

	.hero {
		margin: 0;
		font-family: var(--font-display);
		font-size: var(--text-hero);
		line-height: 1;
		letter-spacing: var(--tracking-display);
		font-variant-numeric: tabular-nums;
	}

	.center {
		text-align: center;
	}

	.center-row {
		display: flex;
		justify-content: center;
	}

	.langs {
		display: flex;
		flex-wrap: wrap;
		justify-content: center;
		gap: 8px;
		margin-bottom: 18px;
	}

	.lang {
		padding: 6px 14px;
		border: 1px solid color-mix(in srgb, currentColor 25%, transparent);
		border-radius: var(--radius-pill);
		color: inherit;
		text-decoration: none;
		font-size: var(--text-body-md);
		opacity: 0.7;
	}

	.lang:hover {
		opacity: 1;
	}

	.lang.active {
		opacity: 1;
		border-color: currentColor;
		font-weight: 600;
	}

	kbd {
		padding: 0 5px;
		border: 1px solid color-mix(in srgb, currentColor 40%, transparent);
		border-radius: var(--radius-xs);
		font-family: var(--font-mono);
		font-size: var(--text-label-sm);
	}

	.error {
		margin: 0;
		font-family: var(--font-mono);
		font-size: var(--text-label-md);
		color: var(--error-color);
	}

	/* --- highscores --- */
	.scores-gap {
		margin-top: 18px;
	}

	.scores {
		display: grid;
		grid-template-columns: repeat(4, minmax(0, 1fr));
		gap: 10px;
	}

	.score-box {
		display: flex;
		flex-direction: column;
		align-items: center;
		gap: 8px;
		padding: 18px 8px 14px;
		background: var(--sub-alt-color);
		border: 1px solid var(--rule);
		border-radius: var(--radius-sm);
	}

	.score-value {
		font-family: var(--font-display);
		font-size: var(--text-title-lg);
		line-height: 1;
		letter-spacing: var(--tracking-display);
		font-variant-numeric: tabular-nums;
	}

	.score-label {
		color: var(--sub-color);
		text-align: center;
	}

	.score-box.beat {
		border-color: var(--success-color);
	}

	.score-box.beat .score-value {
		color: var(--success-color);
	}

	/* --- playing --- */
	.top-row {
		display: flex;
		align-items: flex-end;
		gap: 18px;
	}

	.clock {
		transition:
			opacity 200ms,
			color 200ms;
	}

	.clock.idle {
		opacity: 0.4;
	}

	.clock.low,
	.clock.hit {
		color: var(--error-color);
	}

	.time-flash {
		padding-bottom: 6px;
		font-family: var(--font-mono);
		font-size: var(--text-body);
		font-weight: 600;
		color: var(--error-color);
		opacity: 0;
	}

	.time-flash.good {
		color: var(--success-color);
	}

	.solved {
		margin-left: auto;
	}

	.streak {
		display: flex;
		flex-direction: column;
		gap: 8px;
	}

	.streak-label {
		display: flex;
		align-items: baseline;
		gap: 10px;
		color: var(--dim);
	}

	.streak-count {
		display: inline-block;
		font-family: var(--font-display);
		font-size: var(--text-title-sm);
		letter-spacing: 0;
		line-height: 1;
		text-transform: none;
		color: var(--main-color);
	}

	.track {
		height: 6px;
		border-radius: var(--radius-xs);
		background: var(--rule);
		overflow: hidden;
	}

	.fill {
		height: 100%;
		background: var(--success-color);
		border-radius: var(--radius-xs);
		transition: width 220ms ease;
	}

	.levels {
		display: grid;
		grid-template-columns: repeat(4, minmax(0, 1fr));
		gap: 3px;
	}

	.level {
		text-align: center;
		padding: 3px 0;
		border-radius: var(--radius-xs);
		color: var(--sub-color);
		border: 1px solid var(--rule);
	}

	.level.reached {
		color: var(--bg-color);
		background: var(--success-color);
		border-color: var(--success-color);
	}

	.card {
		display: flex;
		flex-direction: column;
		gap: 26px;
	}

	.prompt {
		margin: 0;
		font-family: var(--font-display);
		font-style: italic;
		font-size: var(--text-hero);
		line-height: 1.15;
		letter-spacing: var(--tracking-display);
		text-align: center;
		overflow-wrap: anywhere;
	}

	.answer-line {
		margin: 0;
		text-align: center;
		font-family: var(--font-body);
		font-size: var(--text-title-md);
		line-height: 2.05;
	}

	.blank {
		display: inline-block;
		min-width: 220px;
		text-align: center;
		color: var(--main-color);
		border-bottom: 2px solid var(--main-color);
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

	.card :global(.skip) {
		align-self: center;
	}

	.outcome {
		display: flex;
		align-items: center;
		gap: 14px;
		flex-wrap: wrap;
		min-height: 28px;
	}

	.outcome-pill {
		flex: 0 0 auto;
		white-space: nowrap;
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

	.gloss-note {
		font-family: var(--font-mono);
		font-size: var(--text-label-md);
		color: var(--sub-color);
	}

	.gloss-strong {
		font-family: var(--font-body);
		font-size: var(--text-body);
		font-weight: 600;
	}

	.attempt {
		font-family: var(--font-mono);
		font-size: var(--text-label-md);
		color: var(--error-color);
		text-decoration: line-through;
		text-decoration-color: color-mix(in srgb, var(--error-color) 60%, transparent);
	}

	/* --- over --- */
	.complete-stats {
		display: flex;
		flex-wrap: wrap;
		gap: 10px 28px;
		padding: 14px 0;
		border-top: 1px solid var(--rule);
		border-bottom: 1px solid var(--rule);
		font-family: var(--font-mono);
		font-size: var(--text-label-md);
		color: var(--dim);
	}

	.complete-stat {
		display: flex;
		align-items: baseline;
		gap: 8px;
	}

	.complete-stat b {
		font-weight: 600;
		color: var(--main-color);
	}

	.ledger {
		display: flex;
		flex-direction: column;
		max-height: min(32vh, 280px);
		overflow-y: auto;
		border-top: 1px solid var(--rule);
		padding-right: 6px;
	}

	.ledger-row {
		display: grid;
		grid-template-columns: 3.5rem minmax(0, 1fr) auto 0.75rem;
		gap: 14px;
		align-items: baseline;
		padding: 8px 4px 8px 0;
		border: 0;
		border-bottom: 1px solid var(--rule);
		background: transparent;
		color: inherit;
		font: inherit;
		text-align: left;
		cursor: pointer;
	}

	.ledger-row:hover {
		background: color-mix(in srgb, var(--sub-color) 10%, transparent);
	}

	.ledger-row:focus-visible {
		outline: var(--focus-ring);
		outline-offset: var(--focus-offset);
	}

	.ledger-go {
		font-family: var(--font-mono);
		font-size: var(--text-label-md);
		color: var(--sub-color);
		text-align: center;
	}

	.ledger-rank,
	.ledger-time {
		font-family: var(--font-mono);
		font-size: var(--text-label-sm);
		color: var(--sub-color);
		font-variant-numeric: tabular-nums;
	}

	.ledger-time {
		color: var(--dim);
	}

	.ledger-word {
		min-width: 0;
	}

	/* --- footer --- */
	footer {
		display: flex;
		align-items: center;
		gap: 26px;
		flex-wrap: nowrap;
		padding: 14px 44px;
		border-top: 1px solid var(--rule);
		font-family: var(--font-mono);
		font-size: var(--text-label-sm);
		color: var(--dim);
	}

	.stat {
		display: flex;
		align-items: center;
		gap: 7px;
		white-space: nowrap;
	}

	.stat-value {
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

	.sound-toggle {
		margin-left: auto;
		white-space: nowrap;
		padding: 0;
		border: 0;
		background: none;
		font: inherit;
		letter-spacing: var(--tracking-control);
		color: var(--sub-color);
		cursor: pointer;
	}

	.sound-toggle[aria-pressed='true'] {
		color: var(--main-color);
	}

	.sound-toggle:focus-visible {
		outline: var(--focus-ring);
		outline-offset: var(--focus-offset);
	}

	@media (max-width: 700px) {
		header,
		footer {
			padding-left: 16px;
			padding-right: 16px;
		}

		.stage {
			padding: 0 16px 24px;
		}

		/* One line, however big the streak gets: the decorative meter goes and
		   the gaps tighten (the numbers themselves are what matter). */
		footer {
			gap: 14px;
		}

		.meter {
			display: none;
		}

		.scores {
			grid-template-columns: repeat(2, minmax(0, 1fr));
		}

		/* Recap: fit the phone. The ledger takes whatever height is left and
		   scrolls inside itself, so it shows as many rows as there is room for. */
		.screen.fit {
			height: 100dvh;
			min-height: 0;
		}

		.fit .stage {
			justify-content: flex-start;
			padding-bottom: 12px;
		}

		.fit .column.over {
			flex: 1 1 auto;
			min-height: 0;
			gap: 14px;
			padding-top: 4px;
		}

		.fit .ledger {
			flex: 1 1 auto;
			min-height: 96px;
			max-height: none;
		}

		.fit .complete-stats {
			padding: 10px 0;
		}

		.fit .scores {
			grid-template-columns: repeat(4, minmax(0, 1fr));
			gap: 6px;
		}

		.fit .score-box {
			gap: 4px;
			padding: 10px 2px 8px;
		}

		.fit .score-value {
			font-size: var(--text-title-md);
		}

		.blank {
			min-width: 0;
			width: 100%;
		}

		.card :global(.skip kbd) {
			display: none;
		}

		.ledger-row {
			grid-template-columns: 3rem minmax(0, 1fr) auto 0.75rem;
		}

		.column :global(.btn) {
			width: 100%;
			min-height: var(--control-h-touch);
		}
	}
</style>
