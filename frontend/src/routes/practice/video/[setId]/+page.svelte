<script lang="ts">
	import Button from '$lib/ui/Button.svelte';
	import { videoKindLabel } from '$lib/practice/videoSets';
	import { isAccentSlip } from '$lib/practice/grading';
	import { onDestroy, onMount, tick, untrack } from 'svelte';
	import { SvelteSet } from 'svelte/reactivity';
	import { deserialize } from '$app/forms';
	import { goto, invalidateAll } from '$app/navigation';
	import ExitControl from '$lib/ExitControl.svelte';
	import TargetText from '$lib/TargetText.svelte';
	import { learnerSlice } from '$lib/practice/learnerTokens';
	import { provideTextContext } from '$lib/provideTextContext.svelte';
	import { vocabularyKey } from '$lib/textReport';
	import type { StageControl } from '$lib/readerUi.svelte';
	import { isStageable, MAX_STAGED_WORDS, type StageWord } from '$lib/practice/excerptWords';
	import RosterStrip from '$lib/practice/RosterStrip.svelte';
	import AccentRow from '$lib/practice/AccentRow.svelte';
	import { mobile } from '$lib/mobile.svelte';
	import { nativeLanguageStore } from '$lib/nativeLanguage.svelte';
	import AudioContextPlayer, { type PlayerLoaded } from '$lib/AudioContextPlayer.svelte';
	import DictationFeedback from '$lib/practice/DictationFeedback.svelte';
	import { activeWord, alignTimings, matchSurfaces, type WordTiming } from '$lib/practice/dictationLogic';
	import { wordRange, type PlayRange } from '$lib/audio/playerLogic';
	import SessionArc, { type ArcItem } from '$lib/SessionArc.svelte';
	import StudySettings from '$lib/StudySettings.svelte';
	import { createShadowRecorder } from '$lib/shadowRecorder.svelte';
	import RecordButton from '$lib/RecordButton.svelte';
	import ShadowLine from '$lib/ShadowLine.svelte';
	import ShadowReport from '$lib/ShadowReport.svelte';
	import TakeWaveform from '$lib/practice/TakeWaveform.svelte';
	import { pollProsody, type ShadowProsody, type ShadowResult } from '$lib/shadowScoring';
	import { captureAnalytics } from '$lib/analytics';
	import { alignLine, gradeLocally } from '$lib/practice/grading';
	import {
		fxArcSegment,
		fxCorrectTarget,
		fxFillSegments,
		fxLightArc,
		fxPill,
		fxRevealUp,
		fxStreak,
		fxWrongTarget,
		setSoundOn,
		sfx,
		unlockAudio
	} from '$lib/practice/rewardFx';
	import { readSoundPref, writeSoundPref } from '$lib/practice/soundPref';
	import { tierDirection } from '$lib/practice/videoRecap';
	import { formatClockRange } from '$lib/formatClock';
	import { m } from '$lib/paraglide/messages.js';
	import { APP_NAME } from '$lib/brand';
	import type { Item } from '$lib/gen/practice/v1/practice_pb';
	import type { Token } from '$lib/gen/text/v1/text_pb';
	import type { PageData } from './$types';

	// The runner has a header, stage, outcome row and footer. Each video item
	// kind renders as an exercise (comprehension, meaning, use and so on).
	//
	// Adaptive sets (set.adaptive) practise a roster fixed on Begin: the
	// staged new words plus a few saved ones for review. The server creates
	// each word item as the previous answer lands, so the item list grows as
	// the set goes and the header shows the roster's progress instead of a
	// fixed arc.

	let { data }: { data: PageData } = $props();

	type Prompt = {
		instruction?: string;
		word?: string;
		lemma?: string;
		sentence?: string;
		text?: string;
		meaning?: string;
		has_audio?: boolean;
		needs_save?: boolean;
		options?: string[];
		before?: string;
		after?: string;
		hint?: string;
		audio_start?: number;
		audio_end?: number;
		section?: string;
		again?: boolean;
	};
	type Answer = { translation?: string; text?: string; correct?: string };
	type Attempt = { status: string; correct: boolean | null; feedback: string };
	type SubmitResult = { status: string; correct: boolean; feedback: string };

	const STREAK_METER_MAX_BARS = 6;
	// Emphasizes the word a meaning card asks about, inside its sentence.
	const TARGET_WORD_STYLE = 'font-weight: 600; color: var(--main-color)';

	function parse<T>(json: string): T | null {
		if (!json) return null;
		try {
			return JSON.parse(json) as T;
		} catch {
			return null;
		}
	}

	const set = $derived(data.practiceSet);
	const threadHref = $derived(`/thread/${set.threadId}`);
	// Resume the video where the practiced passage ends (thread page seeks on ?t=).
	const resumeHref = $derived(
		set.excerpt ? `${threadHref}?t=${Math.floor(Number(set.excerpt.endMillis) / 1000)}` : threadHref
	);
	const items = $derived(set.items.filter((item) => item.status !== 'omitted'));
	const nextItem = $derived(items.find((item) => !item.completed && item.status === 'ready') ?? null);
	const waiting = $derived(
		!nextItem && items.some((item) => !item.completed && item.status === 'pending')
	);
	const finished = $derived(set.status === 'completed' || (!nextItem && !waiting));

	// An answered item stays on screen (verdict + Next) after the reload that
	// marks it completed, so it is pinned by id rather than read off the queue.
	let pinnedId = $state<string | null>(null);
	const card = $derived(pinnedId ? (items.find((item) => item.id === pinnedId) ?? null) : nextItem);
	const prompt = $derived(card ? (parse<Prompt>(card.promptJson) ?? {}) : {});
	const total = $derived(items.length);
	const currentIndex = $derived(card ? items.indexOf(card) : items.filter((i) => i.completed).length);

	// The listen-first screen only opens a fresh set (for an adaptive set, one
	// not yet begun); a resumed one goes straight back to its next activity.
	let started = $state(false);
	const showIntro = $derived(
		!started &&
			(set.adaptive
				? set.status === 'active' && !set.begun
				: !finished && pinnedId === null && items.every((item) => !item.completed))
	);

	// --- Adaptive roster -------------------------------------------------------
	const roster = $derived(set.roster);
	const learnedCount = $derived(roster.filter((word) => word.status === 'learned').length);
	const showRoster = $derived(set.adaptive && roster.length > 0);

	function isWordKind(kind: string) {
		return kind === 'recognition' || kind === 'meaning' || kind === 'cloze' || kind === 'use';
	}
	// Word items carry their word's token in token_start.
	const cardWord = $derived(
		card && isWordKind(card.kind) ? (roster.find((word) => word.tokenPosition === card.tokenStart) ?? null) : null
	);
	// The card's step on its word's ladder, counted from where the word
	// started; fixed per card, unlike the word's live rung.
	const cardStep = $derived.by(() => {
		if (!card || !cardWord) return null;
		const at = cardWord.ladder.indexOf(card.kind);
		if (at < 0) return null;
		return { step: at - cardWord.startRung + 1, steps: cardWord.ladder.length - cardWord.startRung };
	});
	// The word the last answer finished, shown in the outcome row.
	let learnedWord = $state('');

	// --- Listen first: staging the excerpt's new words ------------------------
	// The server stages the excerpt's rarest unsaved words; the learner can drop
	// any of them or tap in others. Nothing is saved until Begin.
	// The set's text, loaded once by the server and shared by every surface below
	// (TargetText picks its token range from it). savedSenses is the one live map
	// all of them mutate, so a word saved on one screen is underlined on the rest.
	const textCtx = provideTextContext(
		() => data.textContext,
		() => data.practiceSet.textId
	);
	const savedSenses = textCtx.savedSenses;
	// Seeded once: a reload (Begin's own, or a poll) must not undo the
	// learner's toggles.
	const initialCandidates = untrack(() => data.candidates);
	const staged = new SvelteSet<string>(initialCandidates.map((word) => word.key));
	let addedWords = $state<StageWord[]>([]);
	// Chips stay in place once shown, staged or dropped, so a drop can be undone.
	const chipWords = $derived([...initialCandidates, ...addedWords]);
	const stagedWords = $derived(chipWords.filter((word) => staged.has(word.key)));
	let beginning = $state(false);
	// Staged words become an adaptive set's roster, which takes at most
	// MAX_STAGED_WORDS new words; set when a stage was refused for that.
	let stageLimitHit = $state(false);

	function toggleStaged(word: StageWord) {
		if (staged.has(word.key)) {
			staged.delete(word.key);
			stageLimitHit = false;
		} else if (stagedWords.length < MAX_STAGED_WORDS) {
			staged.add(word.key);
		} else {
			stageLimitHit = true;
		}
	}

	// Saved words the server suggests reviewing in an adaptive set; all kept
	// unless the learner drops them. Seeded once, like the staged words.
	const reviewCandidates = untrack(() => data.practiceSet.reviewCandidates);
	const reviewing = new SvelteSet<string>(reviewCandidates.map((word) => word.userWordId));
	const reviewWords = $derived(reviewCandidates.filter((word) => reviewing.has(word.userWordId)));

	function toggleReview(id: string) {
		if (reviewing.has(id)) reviewing.delete(id);
		else reviewing.add(id);
	}

	const stageControl: StageControl = {
		isStaged: (key) => staged.has(key),
		toggle: (token: Token) => {
			if (!data.textContext || !isStageable(token, savedSenses)) return;
			const key = vocabularyKey(token);
			const known = chipWords.find((word) => word.key === key);
			if (known) {
				toggleStaged(known);
				return;
			}
			if (stagedWords.length >= MAX_STAGED_WORDS) {
				stageLimitHit = true;
				return;
			}
			addedWords.push({ key, lemma: token.lemma, position: token.position });
			staged.add(key);
		}
	};

	async function begin() {
		if (beginning) return;
		unlockAudio();
		// An adaptive set always begins on the server, which fixes its roster
		// even when no new words were staged.
		if (set.adaptive || stagedWords.length > 0) {
			const formData = new FormData();
			formData.set(
				'targets',
				JSON.stringify(stagedWords.map((word) => ({ textId: set.textId, tokenPosition: word.position })))
			);
			formData.set('adaptive', String(set.adaptive));
			formData.set('review', JSON.stringify(reviewWords.map((word) => word.tokenPosition)));
			beginning = true;
			errorMessage = '';
			try {
				await postAction('begin', formData);
				// Reloads the set (its use items no longer ask to save) and the
				// app:dueCount badge.
				await invalidateAll();
			} catch {
				errorMessage = m.practiceErrorGeneric();
				return;
			} finally {
				beginning = false;
			}
		}
		started = true;
	}

	// Sets built since the ten-item layout carry their section in the prompt;
	// older four-item sets fall back to one derived from the kind.
	function sectionOf(item: Item): string {
		const section = parse<Prompt>(item.promptJson)?.section;
		if (section) return section;
		if (item.kind === 'shadow' || item.kind === 'dictation') return 'warmup';
		if (item.kind === 'use') return 'production';
		return 'focus';
	}

	// Kinds answered by picking one of several options.
	function isChoice(kind: string) {
		return kind === 'comprehension' || kind === 'recognition';
	}

	const kindLabel = videoKindLabel;

	const arcItems = $derived<ArcItem[]>(
		items.map((item) => {
			const attempt = parse<Attempt>(item.attemptJson);
			return {
				section: sectionOf(item),
				completed: item.completed,
				outcome: attempt?.correct === true ? 'correct' : attempt?.correct === false ? 'wrong' : ''
			};
		})
	);
	const sectionItems = $derived(
		card ? items.filter((item) => sectionOf(item) === sectionOf(card)) : []
	);
	const sectionPosition = $derived(card ? sectionItems.indexOf(card) + 1 : 0);

	let answer = $state('');
	const accentVariant = $derived(mobile.active ? 'dock' : 'inline');
	let attempt = $state('');
	// The cloze hint (a gloss) stays hidden until asked for; keyed by item so
	// it resets on the next card.
	let hintShownFor = $state('');
	let chosenOption = $state<number | null>(null);
	let verdict = $state<'correct' | 'wrong' | null>(null);
	let submitting = $state(false);
	// Next/Enter pressed after the verdict but before the background save and
	// reload land: the next card comes from the reloaded queue, so the advance
	// waits for it rather than re-showing the answered card.
	let advanceQueued = $state(false);
	let errorMessage = $state('');
	let submissionId = $state('');
	let inputEl: HTMLInputElement | HTMLTextAreaElement | undefined = $state();
	let combo = $state(0);
	let correctCount = $state(0);
	let answeredCount = $state(0);
	const done = $derived(verdict !== null);

	const accuracy = $derived(
		answeredCount > 0 ? Math.round((correctCount / answeredCount) * 100) : null
	);
	const streakBars = $derived(
		Array.from({ length: Math.min(combo, STREAK_METER_MAX_BARS) }, (_, i) => 6 + i * 3)
	);

	// --- Rewards: sound, motion, section interstitials -----------------------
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

	let stageEl: HTMLElement | undefined = $state();
	let headerArcEl: HTMLElement | undefined = $state();
	let streakCountEl: HTMLElement | undefined = $state();
	let meterEl: HTMLElement | undefined = $state();

	// The element the learner answered with, which the reward animates.
	function answeredElement(kind: string): Element | null {
		if (!stageEl) return null;
		if (isChoice(kind)) return stageEl.querySelector(`[data-opt="${chosenOption}"]`);
		if (kind === 'meaning' || kind === 'cloze') return stageEl.querySelector('.blank');
		return stageEl.querySelector('.passage.centered');
	}

	async function playVerdict(index: number, kind: string, correct: boolean) {
		await tick();
		const pill = stageEl?.querySelector('.outcome-pill');
		if (correct) {
			sfx.correct(combo);
			fxCorrectTarget(answeredElement(kind));
			fxPill(pill, true);
			fxArcSegment(headerArcEl?.querySelector(`[data-seg="${index}"]`));
			fxStreak(streakCountEl, meterEl?.lastElementChild);
		} else {
			sfx.wrong();
			fxWrongTarget(answeredElement(kind));
			fxPill(pill, false);
		}
	}

	// A roster word just cleared its ladder: its group in the header lights up.
	async function celebrateWord(id: string) {
		await tick();
		sfx.section();
		fxArcSegment(headerArcEl?.querySelector(`[data-word="${id}"]`));
	}

	const stageLabels: Record<string, () => string> = {
		warmup: m.practiceVideoStageWarmup,
		focus: m.practiceVideoStageFocus,
		production: m.practiceVideoStageProduction,
		transfer: m.practiceVideoStageTransfer
	};
	function stageLabel(section: string) {
		return stageLabels[section]?.() ?? section;
	}

	// Between sections the stage briefly shows the finished section's score,
	// then carries on by itself (a click or ↵ skips the wait).
	const INTERSTITIAL_MS = 1900;
	type Interstitial = { section: string; next: string; correct: number; outcomes: string[] };
	let interstitial = $state<Interstitial | null>(null);
	let interstitialTimer: number | undefined;
	let interstitialSegsEl: HTMLElement | undefined = $state();

	async function openInterstitial(section: string, next: string) {
		const outcomes = arcItems.filter((a) => a.section === section).map((a) => a.outcome ?? '');
		interstitial = {
			section,
			next,
			correct: outcomes.filter((o) => o === 'correct').length,
			outcomes
		};
		sfx.section();
		await tick();
		fxFillSegments(Array.from(interstitialSegsEl?.children ?? []));
		window.clearTimeout(interstitialTimer);
		interstitialTimer = window.setTimeout(continueFromInterstitial, INTERSTITIAL_MS);
	}

	function continueFromInterstitial() {
		window.clearTimeout(interstitialTimer);
		interstitial = null;
	}
	// onDestroy also runs after a server render, where there is no window.
	onDestroy(() => {
		if (interstitialTimer !== undefined) clearTimeout(interstitialTimer);
	});

	// The item's target is only sent once it is completed, so this is empty
	// until the post-answer reload lands.
	function revealedFor(item: Item): string {
		const target = parse<Answer>(item.answerJson);
		if (!target) return '';
		if (item.kind === 'meaning') return target.translation ?? '';
		if (item.kind === 'dictation' || item.kind === 'cloze') return target.text ?? '';
		if (isChoice(item.kind) && target.correct !== undefined) {
			return parse<Prompt>(item.promptJson)?.options?.[Number(target.correct)] ?? '';
		}
		return '';
	}
	const revealed = $derived(card ? revealedFor(card) : '');
	const correctIndex = $derived(
		card && isChoice(card.kind)
			? Number(parse<Answer>(card.answerJson)?.correct ?? Number.NaN)
			: Number.NaN
	);

	// --- Dictation feedback ----------------------------------------------------
	// The answered line is aligned against what was typed; each transcript word
	// is tied to its audio timing (for markers and word replay) and its token
	// (for the hover card).
	let dictPlayer: AudioContextPlayer | undefined = $state();
	let dictRange = $state<PlayRange | null>(null);
	let dictTime = $state(-1);
	let dictLoaded = $state<PlayerLoaded | null>(null);
	const dictDiff = $derived(card?.kind === 'dictation' && done && revealed ? alignLine(attempt, revealed) : null);
	const dictWords = $derived(
		dictDiff ? dictDiff.correct.segments.filter((s) => s.word !== null).map((s) => s.text) : []
	);
	const dictSpans = $derived(dictLoaded ? alignTimings(dictWords, dictLoaded.words as WordTiming[]) : dictWords.map(() => null));
	const dictTokens = $derived.by(() => {
		const known = card ? textCtx.slice(card.tokenStart, card.tokenEnd)?.tokens.filter((t) => t.pos !== 'PUNCT') : undefined;
		if (!known) return { tokens: dictWords.map(() => null) };
		const matched = matchSurfaces(dictWords, known.map((t) => t.surface));
		return { tokens: matched.map((at) => (at === null ? null : known[at])) };
	});
	const dictMarkers = $derived(
		dictDiff
			? dictDiff.words.flatMap((w, i) => {
					const span = dictSpans[i];
					if (w.status === 'hit' || !span) return [];
					return [{ start: span.start, end: span.end, color: w.status === 'near' ? 'var(--label-tense)' : 'var(--error-color)' }];
				})
			: []
	);
	const dictActive = $derived(activeWord(dictSpans, dictTime));

	function replayWord(index: number) {
		const span = dictSpans[index];
		if (!span || !dictPlayer || !dictLoaded) return;
		const next = wordRange(span.start, span.end, dictLoaded.startSec, dictLoaded.endSec);
		// The same word again toggles its loop instead of restarting it.
		if (dictRange && Math.abs(dictRange.start - next.start) < 0.001) {
			dictPlayer.toggleLoop();
			if (!dictPlayer.isPlaying()) void dictPlayer.playRange(next);
			return;
		}
		void dictPlayer.playRange(next);
	}

	// --- Shadowing -----------------------------------------------------------
	// Record -> play it back -> check or redo. The take is scored as soon as
	// it's recorded, but the result stays hidden until the learner checks,
	// then renders the same report as the reader's shadowing takeover.
	const recorder = createShadowRecorder();
	let recordPhase = $state<'idle' | 'recording' | 'scoring'>('idle');
	let shadowAttemptId = $state('');
	let shadowResult = $state<ShadowResult | null>(null);
	let shadowProsody = $state<ShadowProsody | null>(null);
	let stopProsodyPoll: (() => void) | undefined;
	// Playback comes from the local WAV, so it's ready the moment the take
	// ends rather than after the upload lands.
	let takeUrl = $state<string | null>(null);
	let takePeaks = $state<number[]>([]);
	let takeDurationMs = $state(0);
	onDestroy(() => {
		recorder.cancel();
		stopProsodyPoll?.();
		if (takeUrl) URL.revokeObjectURL(takeUrl);
	});

	function clearShadowTake() {
		stopProsodyPoll?.();
		shadowAttemptId = '';
		shadowResult = null;
		shadowProsody = null;
		if (takeUrl) URL.revokeObjectURL(takeUrl);
		takeUrl = null;
		takePeaks = [];
		takeDurationMs = 0;
	}

	async function toggleRecording() {
		if (!card) return;
		if (recordPhase === 'recording') {
			recordPhase = 'scoring';
			const take = await recorder.stop();
			if (!take.ok) {
				errorMessage = m.practiceVideoMicUnavailable();
				recordPhase = 'idle';
				return;
			}
			takeUrl = URL.createObjectURL(take.wav);
			takePeaks = take.peaks;
			takeDurationMs = take.durationMs;
			try {
				const response = await fetch(
					`/api/text/${set.textId}/shadow?start=${card.tokenStart}&end=${card.tokenEnd}`,
					{ method: 'POST', headers: { 'Content-Type': 'audio/wav' }, body: take.wav }
				);
				if (!response.ok) throw new Error('scoring unavailable');
				const result = (await response.json()) as ShadowResult;
				shadowAttemptId = result.attemptId;
				shadowResult = result;
				if (result.prosodyStatus === 'pending') {
					stopProsodyPoll = pollProsody(set.textId, result.attemptId, (status, prosody) => {
						shadowProsody = prosody;
						if (shadowResult) shadowResult.prosodyStatus = status;
					});
				}
			} catch {
				errorMessage = m.practiceVideoScoreFailed();
			}
			recordPhase = 'idle';
			return;
		}
		errorMessage = '';
		clearShadowTake();
		const result = await recorder.start();
		if (result.ok) recordPhase = 'recording';
		else errorMessage = m.practiceVideoMicUnavailable();
	}

	// --- Flow ----------------------------------------------------------------
	onMount(() => {
		submissionId = crypto.randomUUID();
		// Polls while a question is still being generated or a sentence is
		// still being graded, so either appears without a manual refresh.
		const timer = window.setInterval(() => {
			if (waiting || items.some((item) => parse<Attempt>(item.attemptJson)?.status === 'pending')) {
				void invalidateAll();
			}
		}, 3000);
		return () => window.clearInterval(timer);
	});

	$effect(() => {
		if (card && !done && !showIntro) inputEl?.focus();
	});

	function resetForNextCard() {
		answer = '';
		attempt = '';
		chosenOption = null;
		verdict = null;
		errorMessage = '';
		learnedWord = '';
		clearShadowTake();
		recordPhase = 'idle';
		dictPlayer?.reset();
		dictTime = -1;
		dictLoaded = null;
		submissionId = crypto.randomUUID();
	}

	// fromSection: the section just answered, when the card has already moved
	// on by the time this runs (a production answer reloads first).
	function advance(fromSection?: string) {
		const from = fromSection ?? (card ? sectionOf(card) : null);
		pinnedId = null;
		resetForNextCard();
		const to = nextItem ? sectionOf(nextItem) : null;
		if (from && to && from !== to) void openInterstitial(from, to);
	}

	// The one entry point for Next, shared by the button and Enter.
	function requestAdvance() {
		if (!done) return;
		if (submitting) advanceQueued = true;
		else advance();
	}

	async function postAction(action: string, formData: FormData): Promise<Record<string, unknown>> {
		const response = await fetch(`?/${action}`, { method: 'POST', body: formData });
		const result = deserialize(await response.text());
		if (result.type !== 'success') throw new Error(`${action}: ${result.type}`);
		return (result.data ?? {}) as Record<string, unknown>;
	}

	async function submit(giveUp = false) {
		if (!card || submitting || done) return;
		if (card.kind === 'shadow' ? shadowAttemptId === '' : !giveUp && answer.trim() === '') return;

		const answered = card;
		const answeredIndex = items.indexOf(answered);
		const submitted = giveUp ? '' : answer.trim();
		unlockAudio();
		const formData = new FormData();
		formData.set('itemId', answered.id);
		formData.set('submissionId', submissionId);
		formData.set('answer', submitted);
		formData.set('shadowAttemptId', shadowAttemptId);

		// Choice, meaning, cloze and dictation items carry their answer, so the
		// verdict is shown at once; the attempt is recorded in the background.
		// Shadow and use items are graded by the server.
		const local = gradeLocally(answered.kind, submitted, parse<Answer>(answered.answerJson));

		submitting = true;
		errorMessage = '';
		try {
			if (local === null) {
				const saved = (await postAction('submit', formData)).result as SubmitResult;
				if (answered.kind === 'use') {
					// Graded in the background, like a session production card: move
					// on now; the coach's feedback lands in the recap.
					await invalidateAll();
					advance(sectionOf(answered));
					return;
				}
				showVerdict(answered, saved.correct && !giveUp, submitted);
			} else {
				showVerdict(answered, local, submitted);
			}
			const wasLearned = new Set(roster.filter((word) => word.status === 'learned').map((word) => word.userWordId));
			if (local !== null) {
				void playVerdict(answeredIndex, answered.kind, local);
				const saved = (await postAction('submit', formData)).result as SubmitResult;
				if (saved.correct !== local) console.warn('practice grade mismatch', answered.kind, local, saved.correct);
			}
			await invalidateAll();
			if (local === null) void playVerdict(answeredIndex, answered.kind, verdict === 'correct');
			const justLearned = roster.find((word) => word.status === 'learned' && !wasLearned.has(word.userWordId));
			if (justLearned) {
				learnedWord = justLearned.lemma;
				void celebrateWord(justLearned.userWordId);
			}
			if (advanceQueued) {
				advanceQueued = false;
				advance();
			}
		} catch {
			advanceQueued = false;
			errorMessage = m.practiceErrorGeneric();
		} finally {
			submitting = false;
		}
	}

	function showVerdict(answered: Item, correct: boolean, submitted: string) {
		pinnedId = answered.id;
		answeredCount += 1;
		if (correct) {
			verdict = 'correct';
			combo += 1;
			correctCount += 1;
			// Cloze and dictation accept slips; kept to show what was off.
			if (answered.kind === 'cloze' || answered.kind === 'dictation') attempt = submitted;
		} else {
			verdict = 'wrong';
			attempt = isChoice(answered.kind) || answered.kind === 'shadow' ? '' : submitted;
			combo = 0;
		}
	}

	// Shadow lines only: drops the line from the set instead of scoring it.
	async function skipShadow() {
		if (!card || card.kind !== 'shadow' || submitting || done) return;
		const skipped = card;
		const formData = new FormData();
		formData.set('itemId', skipped.id);
		submitting = true;
		errorMessage = '';
		try {
			await postAction('skip', formData);
			await invalidateAll();
			advance(sectionOf(skipped));
		} catch {
			errorMessage = m.practiceErrorGeneric();
		} finally {
			submitting = false;
		}
	}

	function selectOption(index: number) {
		if (done || submitting) return;
		chosenOption = index;
		answer = String(index);
		void submit();
	}

	async function chooseWord(save: boolean) {
		if (!card || submitting) return;
		const formData = new FormData();
		formData.set('itemId', card.id);
		formData.set('save', String(save));
		submitting = true;
		errorMessage = '';
		try {
			await postAction('chooseWord', formData);
			await invalidateAll();
			if (!save) resetForNextCard();
		} catch {
			errorMessage = m.practiceErrorGeneric();
		} finally {
			submitting = false;
		}
	}

	async function abandon() {
		try {
			await postAction('abandon', new FormData());
			await goto('/practice');
		} catch {
			errorMessage = m.practiceErrorGeneric();
		}
	}

	function isInteractiveTarget(target: EventTarget | null) {
		const interactive =
			target instanceof HTMLElement
				? target.closest('button, a, input, textarea, select, [contenteditable="true"], [role="button"]')
				: null;
		return !!interactive && !(interactive instanceof HTMLButtonElement && interactive.disabled);
	}

	function isTextEntryTarget(target: EventTarget | null) {
		return target instanceof HTMLElement && !!target.closest('input, textarea, [contenteditable="true"]');
	}

	function handleKeydown(event: KeyboardEvent) {
		if (interstitial) {
			if (event.key === 'Enter') {
				event.preventDefault();
				continueFromInterstitial();
			}
			return;
		}
		if ((submitting && !done) || !card || showIntro) return;
		if (card.kind === 'dictation' && dictPlayer?.handleShortcut(event)) return;

		const isModEnter = event.key === 'Enter' && (event.ctrlKey || event.metaKey) && !event.altKey;
		if (isModEnter && card.kind === 'use' && !prompt.needs_save) {
			event.preventDefault();
			void submit();
			return;
		}
		const isActionTarget =
			event.target instanceof HTMLElement && !!event.target.closest('button, a, select, [role="button"]');
			if (isModEnter && !done && card.kind !== 'shadow' && card.kind !== 'use' && !isActionTarget) {
				event.preventDefault();
				void submit();
				return;
			}

		if (isTextEntryTarget(event.target)) return;
		if (event.target instanceof HTMLElement && event.target.closest('.footer')) return;

		const optionIndex = Number(event.key) - 1;
		const options = prompt.options ?? [];
		if (
			isChoice(card.kind) &&
			!done &&
			optionIndex >= 0 &&
			optionIndex < options.length &&
			!event.ctrlKey &&
			!event.metaKey &&
			!event.altKey
		) {
			event.preventDefault();
			selectOption(optionIndex);
			return;
		}

		if (event.key === 'Enter' && done && !isInteractiveTarget(event.target)) {
			event.preventDefault();
			requestAdvance();
		}
	}

	const gradedCount = $derived(
		items.filter((item) => typeof parse<Attempt>(item.attemptJson)?.correct === 'boolean').length
	);
	const gradedCorrect = $derived(
		items.filter((item) => parse<Attempt>(item.attemptJson)?.correct === true).length
	);

	// --- Set complete ----------------------------------------------------------
	const recap = $derived(data.recap);
	// Longest run of correct answers, from the arc so a revisit shows it too.
	const bestStreak = $derived.by(() => {
		let best = 0;
		let run = 0;
		for (const a of arcItems) {
			if (a.outcome === 'correct') best = Math.max(best, ++run);
			else if (a.outcome === 'wrong') run = 0;
		}
		return best;
	});
	const movedWords = $derived(
		(recap?.words ?? []).filter((w) => tierDirection(w.strengthFrom, w.strengthTo) === 'up')
	);
	const recapHref = $derived(`/practice/video/${set.setId}/recap`);
	// Written sentences are graded in the background after the learner moves
	// on, so the coach's feedback is surfaced here; the page keeps polling
	// while any grade is pending.
	const sentences = $derived(
		(recap?.items ?? [])
			.filter((item) => item.kind === 'use' && item.attemptStatus !== '')
			.map((item) => ({
				id: item.id,
				lemma: item.lemma,
				text: parse<{ answer?: string }>(item.responseJson)?.answer ?? '',
				slice: learnerSlice(
					parse<{ answer?: string }>(item.responseJson)?.answer ?? '',
					parse<{ tokens?: unknown }>(item.responseJson)?.tokens
				),
				points: item.productionPoints,
				coach:
					item.attemptStatus === 'pending'
						? m.practiceProductionPending()
						: item.attemptStatus === 'failed'
							? m.practiceProductionFailed()
							: item.feedback,
				pending: item.attemptStatus === 'pending'
			}))
			.filter((sentence) => sentence.text !== '')
	);

	let completeEl: HTMLElement | undefined = $state();
	let completeArcEl: HTMLElement | undefined = $state();
	let shownScore = $state<number | null>(null);
	let completePlayed = false;

	// The finished arc lights segment by segment while the score counts up,
	// then a chord, then the stats and actions fade in.
	$effect(() => {
		if (!finished || !completeEl || completePlayed) return;
		completePlayed = true;
		const target = gradedCorrect;
		const segs = Array.from(completeArcEl?.querySelectorAll<HTMLElement>('[data-seg]') ?? []);
		const end = fxLightArc(segs);
		shownScore = 0;
		const step = Math.max(80, (segs.length * 130) / Math.max(1, target));
		const counter = window.setInterval(() => {
			shownScore = Math.min((shownScore ?? 0) + 1, target);
			if (shownScore >= target) window.clearInterval(counter);
		}, step);
		const chord = window.setTimeout(() => sfx.complete(), end);
		completeEl.querySelectorAll('[data-reveal]').forEach((el, i) => fxRevealUp(el, end + 80 + i * 90));
		return () => {
			window.clearInterval(counter);
			window.clearTimeout(chord);
		};
	});
</script>

<svelte:window onkeydown={handleKeydown} />

<svelte:head>
	<title>{m.practiceVideoEyebrow()} · {APP_NAME}</title>
</svelte:head>

<div class="screen">
	<header>
		<span class="eyebrow">{m.practiceVideoEyebrow()}</span>
		{#if showRoster && !showIntro}
			<span class="header-arc" bind:this={headerArcEl}>
				<RosterStrip {roster} current={cardWord?.userWordId ?? ''} />
			</span>
			<span class="counter">{m.practiceVideoWordsLearned({ learned: learnedCount, total: roster.length })}</span>
		{:else if total > 0 && !(set.adaptive && showIntro)}
			<span class="header-arc" bind:this={headerArcEl}>
				<SessionArc items={arcItems} size="runner" variant="live" current={currentIndex} emphasizeCurrent />
			</span>
			<span class="counter">{Math.min(currentIndex + 1, total)} / {total}</span>
		{:else}
			<span class="arc-spacer"></span>
		{/if}
		<div class="header-controls">
			{#if set.status === 'active'}
				<button type="button" class="abandon" onclick={abandon}>
						<svg viewBox="0 0 24 24" width="13" height="13" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M4 22V4M4 4h13l-2 4 2 4H4" /></svg>
						{m.practiceAbandonSet()}
					</button>
			{/if}
			<ExitControl href={resumeHref} label={m.exitLabel()} />
		</div>
	</header>

	<div class="stage" bind:this={stageEl}>
		{#if showIntro}
			<div class="column">
				<div class="section-heading">
					<span class="section-name">{m.practiceVideoListenFirst()}</span>
					{#if stagedWords.length > 0 || reviewWords.length > 0}
						<span class="section-count">
							{#if stagedWords.length > 0}<span class="to-add">{m.practiceVideoToAdd({ count: stagedWords.length })}</span>{/if}
							{#if stagedWords.length > 0 && reviewWords.length > 0}·{/if}
							{#if reviewWords.length > 0}<span class="to-review">{m.practiceVideoToReview({ count: reviewWords.length })}</span>{/if}
						</span>
					{/if}
				</div>
				<p class="passage">
					{#if set.excerpt}<TargetText
							tokenStart={set.excerpt.tokenStart}
							tokenEnd={set.excerpt.tokenEnd}
							stage={stageControl}
							fallback={set.excerpt.text}
						/>{/if}
				</p>
				{#if chipWords.length > 0 || reviewCandidates.length > 0}
					<div class="stage-chips">
						{#each chipWords as word (word.key)}
							{@const on = staged.has(word.key)}
							<button
								type="button"
								class="stage-chip"
								class:dropped={!on}
								aria-pressed={on}
								aria-label={on ? m.practiceVideoUnstageWord() : m.practiceVideoStageWord()}
								disabled={beginning}
								onclick={() => toggleStaged(word)}
							>
								<span class="stage-lemma">{word.lemma}</span><span class="stage-mark" aria-hidden="true"
									>{on ? '×' : '+'}</span
								>
							</button>
						{/each}
						{#each reviewCandidates as word (word.userWordId)}
							{@const on = reviewing.has(word.userWordId)}
							<button
								type="button"
								class="stage-chip review"
								class:dropped={!on}
								aria-pressed={on}
								aria-label={on ? m.practiceVideoUnreviewWord() : m.practiceVideoReviewWord()}
								title={word.gloss}
								disabled={beginning}
								onclick={() => toggleReview(word.userWordId)}
							>
								<span class="stage-lemma">{word.lemma}</span><span class="stage-mark" aria-hidden="true"
									>{on ? '×' : '+'}</span
								>
							</button>
						{/each}
					</div>
				{/if}
				{#if stageLimitHit}
					<p class="hint">{m.practiceVideoStageLimit({ count: MAX_STAGED_WORDS })}</p>
				{/if}
				{#if set.excerpt?.hasAudio}
					<div class="audio-context">
						<AudioContextPlayer
							textId={set.textId}
							tokenStart={set.excerpt.tokenStart}
							tokenEnd={set.excerpt.tokenEnd}
							onPlayback={() =>
								captureAnalytics('practice excerpt played', { language: set.language, stage: 'opening' })}
						/>
					</div>
				{:else}
					<p class="hint">{m.practiceVideoNoAudio()}</p>
				{/if}
				{#if errorMessage}
					<p class="hint error">{errorMessage}</p>
				{/if}
				<div class="actions">
					<Button disabled={beginning} onclick={begin}>
						{stagedWords.length > 0
							? m.practiceVideoBeginAdd({ count: stagedWords.length })
							: m.practiceVideoBegin()}
					</Button>
				</div>
			</div>
		{:else if interstitial}
			<div class="column interstitial" role="status">
				<p class="inter-eyebrow">{stageLabel(interstitial.section)} ✓</p>
				<p class="inter-score">{interstitial.correct}/{interstitial.outcomes.length}</p>
				<div class="inter-segs" bind:this={interstitialSegsEl} aria-hidden="true">
					{#each interstitial.outcomes as outcome, i (i)}
						<span class={`inter-seg ${outcome}`}></span>
					{/each}
				</div>
				<div class="inter-timer" style={`--inter-ms:${INTERSTITIAL_MS}ms`} aria-hidden="true"><span></span></div>
				<Button onclick={continueFromInterstitial}>
					{stageLabel(interstitial.next)} <kbd>↵</kbd>
				</Button>
			</div>
		{:else if card && (pinnedId !== null || !finished)}
			<form
				class="column"
				onsubmit={(e) => {
					e.preventDefault();
					if (done) requestAdvance();
					else void submit();
				}}
			>
				<div class="section-heading">
					<span class="section-name"
						>{kindLabel(card.kind)}{#if prompt.again}<span class="again"> · {m.practiceVideoAgain()}</span>{/if}</span
					>
					{#if set.adaptive}
						{#if cardStep}
							<span class="section-count">{m.practiceVideoWordStep(cardStep)}</span>
						{/if}
					{:else}
						<span class="section-count">{sectionPosition} / {sectionItems.length}</span>
					{/if}
				</div>

				{#if card.kind === 'use'}
					<div class="production-prompt">
						<p class="prompt-label">{m.practiceProductionPrompt()}</p>
						<p class="prompt-lemma">{prompt.word}</p>
						{#if prompt.meaning}
							<p class="production-translation">{prompt.meaning}</p>
						{/if}
						{#if prompt.needs_save}
							<p class="production-guidance">{m.practiceVideoSaveToWrite()}</p>
						{:else}
							<p class="production-guidance">{m.practiceProductionGuidance()}</p>
							<p class="production-stretch">{m.practiceProductionStretch()}</p>
						{/if}
					</div>
					{#if !prompt.needs_save}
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
						{#if !done}
							<AccentRow input={inputEl} language={set.language} bind:value={answer} variant={accentVariant} />
						{/if}
					{/if}
				{:else if isChoice(card.kind)}
					{#if card.kind === 'recognition'}
						<p class="prompt-label">{m.practiceRecognitionPrompt()}</p>
						<p class="prompt-lemma">{prompt.word}</p>
					{:else}
						<p class="prompt-lemma">{prompt.instruction}</p>
					{/if}
					<div
						class="options"
						role="group"
						aria-label={card.kind === 'recognition' ? m.practiceRecognitionPrompt() : prompt.instruction}
					>
						{#each prompt.options ?? [] as option, i (i)}
							<button
								type="button"
								class="option"
								data-opt={i}
								aria-keyshortcuts={String(i + 1)}
								class:correct-option={done && i === correctIndex}
								class:wrong-option={verdict === 'wrong' && i === chosenOption}
								disabled={submitting || done}
								onclick={() => selectOption(i)}
							>
								<span class="option-key" aria-hidden="true">{i + 1}</span>
								{option}
							</button>
						{/each}
					</div>
				{:else if card.kind === 'meaning'}
					<p class="prompt-label">{m.practiceVideoMeaningPrompt()}</p>
					<p class="prompt-lemma">{prompt.word}</p>
					{#if prompt.lemma && prompt.word && prompt.lemma.toLowerCase() !== prompt.word.toLowerCase()}
						<p class="prompt-label">{m.practiceVideoMeaningFromLemma({ lemma: prompt.lemma })}</p>
					{/if}
					<!-- The sentence stays plain until answered: hovering would hand over the
					     meaning being asked for. -->
					<p class="passage">
						{#if set.excerpt}<TargetText
								tokenStart={set.excerpt.tokenStart}
								tokenEnd={set.excerpt.tokenEnd}
								hoverable={done}
								styleFor={(token) => (token.position === card?.tokenStart ? TARGET_WORD_STYLE : undefined)}
								fallback={prompt.sentence ?? ''}
							/>{:else}{prompt.sentence}{/if}
					</p>
					<p class="passage centered" class:answered={done}>
						<span class="blank" class:filled={done} class:wrong={verdict === 'wrong'}>
							{#if done}{revealed || attempt}{:else}<input
									bind:this={inputEl}
									bind:value={answer}
									type="text"
									aria-label={m.practiceVideoMeaningAnswerLabel()}
									autocomplete="off"
									autocapitalize="off"
									spellcheck="false"
									disabled={submitting}
								/>{/if}
						</span>
					</p>
					{#if !done}
						<AccentRow input={inputEl} language={nativeLanguageStore.current} bind:value={answer} variant={accentVariant} />
					{/if}
				{:else if card.kind === 'cloze'}
					<p class="prompt-label">{m.practiceVideoClozePrompt()}</p>
					{#snippet blank()}
						<span class="blank" class:filled={done} class:wrong={verdict === 'wrong'}
							>{#if done}{revealed || attempt}{:else}<input
									bind:this={inputEl}
									bind:value={answer}
									type="text"
									aria-label={m.practiceBlankLabel()}
									autocomplete="off"
									autocapitalize="off"
									spellcheck="false"
									disabled={submitting}
								/>{/if}</span
						>
					{/snippet}
					{#snippet plainCloze()}{prompt.before}
						{@render blank()}
						{prompt.after}{/snippet}
					<div class="accent-group tight">
						<p class="passage" class:answered={done}>
							{#if prompt.audio_start !== undefined && prompt.audio_end !== undefined}<TargetText
									tokenStart={prompt.audio_start}
									tokenEnd={prompt.audio_end}
									slots={{ [card.tokenStart]: blank }}
									fallback={plainCloze}
								/>{:else}{@render plainCloze()}{/if}
						</p>
						{#if !done}
							<AccentRow input={inputEl} language={set.language} bind:value={answer} variant={accentVariant} />
						{/if}
					</div>
					{#if prompt.hint}
						{#if done || hintShownFor === card.id}
							<p class="production-translation">{prompt.hint}</p>
						{:else}
							<Button variant="secondary" class="hint-toggle" onclick={() => (hintShownFor = card?.id ?? '')}>
								{m.practiceShowHint()}
							</Button>
						{/if}
					{/if}
					{#if done && prompt.has_audio && prompt.audio_start !== undefined && prompt.audio_end !== undefined}
						<div class="audio-context">
							<AudioContextPlayer textId={set.textId} tokenStart={prompt.audio_start} tokenEnd={prompt.audio_end} />
						</div>
					{/if}
				{:else if card.kind === 'dictation'}
					<p class="prompt-label">
						{prompt.has_audio ? m.practiceVideoDictationPrompt() : m.practiceVideoDictationRecallPrompt()}
					</p>
					{#if prompt.has_audio}
						<div class="audio-context">
							<AudioContextPlayer
								bind:this={dictPlayer}
								bind:range={dictRange}
								textId={set.textId}
								tokenStart={card.tokenStart}
								tokenEnd={card.tokenEnd}
								layout="full"
								markers={dictMarkers}
								ontime={(t) => (dictTime = t)}
								onloaded={(info) => (dictLoaded = info)}
							/>
						</div>
					{/if}
					{#if done && revealed && dictDiff}
						<DictationFeedback
							diff={dictDiff}
							passed={verdict === 'correct'}
							textId={set.textId}
							tokens={dictTokens.tokens}
							{savedSenses}
							playable={dictSpans.map((s) => s !== null)}
							activeIndex={dictActive}
							onword={replayWord}
						/>
					{:else if done}
						<p class="passage centered answered">{attempt}</p>
					{:else}
						<div class="accent-group">
							<input
								class="line-answer"
								bind:this={inputEl}
								bind:value={answer}
								type="text"
								aria-label={m.practiceVideoDictationAnswerLabel()}
								placeholder={m.practiceVideoDictationPlaceholder()}
								autocomplete="off"
								autocapitalize="off"
								spellcheck="false"
								disabled={submitting}
							/>
							<AccentRow input={inputEl} language={set.language} bind:value={answer} variant={accentVariant} />
						</div>
					{/if}
				{:else if card.kind === 'shadow'}
					<p class="prompt-label">{m.practiceVideoShadowPrompt()}</p>
					<p class="passage centered">
						{#if done && shadowResult}
							<ShadowLine
								tokenStart={card.tokenStart}
								tokenEnd={card.tokenEnd}
								text={prompt.text ?? ''}
								words={shadowResult.words}
							/>
						{:else}
							<TargetText tokenStart={card.tokenStart} tokenEnd={card.tokenEnd} fallback={prompt.text ?? ''} />
						{/if}
					</p>
					<div class="audio-context">
						<AudioContextPlayer textId={set.textId} tokenStart={card.tokenStart} tokenEnd={card.tokenEnd} />
					</div>
					<div class="audio-context">
						<TakeWaveform
							textId={set.textId}
							tokenStart={card.tokenStart}
							tokenEnd={card.tokenEnd}
							recording={recordPhase === 'recording'}
							levels={recorder.levels}
							peaks={takePeaks}
							durationMs={takeDurationMs}
							{takeUrl}
							words={done ? (shadowResult?.words ?? []) : []}
						/>
					</div>
					{#if done && shadowResult}
						<ShadowReport result={shadowResult} prosody={shadowProsody} />
					{/if}
				{/if}

				{#if errorMessage}
					<p class="hint error">{errorMessage}</p>
				{/if}

				{#if done}
					<div class="outcome">
						{#if card.kind === 'dictation' && dictDiff}
							<span class="dictation-hint">{m.dictationHoverHint()}</span>
						{:else}
							<span class="outcome-pill" class:missed={verdict === 'wrong'}>
								{#if verdict === 'wrong'}
									{m.practiceMissedPill()}
								{:else if combo > 1}
									✓ {m.practiceCorrectPill({ count: combo })}
								{:else}
									✓ {m.practiceCorrectPillFirst()}
								{/if}
							</span>
						{/if}
						{#if verdict === 'wrong' && attempt !== '' && attempt !== revealed && card.kind !== 'dictation'}
							<span class="attempt">{attempt}</span>
						{/if}
						{#if verdict === 'correct' && card.kind === 'cloze' && revealed && attempt !== revealed}
							<span class="outcome-note">
								{isAccentSlip(attempt, revealed)
									? m.practiceVideoClozeAccent({ answer: revealed })
									: m.practiceVideoClozeSpelling({ answer: revealed })}
							</span>
						{/if}
						{#if learnedWord}
							<span class="outcome-note learned">✓ {m.practiceVideoWordLearned({ word: learnedWord })}</span>
						{/if}
						<Button class="next" type="submit">{m.practiceNextButton()}</Button>
					</div>
				{:else if card.kind === 'use'}
					<div class="actions production-actions">
						{#if prompt.needs_save}
							<Button disabled={submitting} onclick={() => chooseWord(true)}>
								{m.practiceVideoSaveAndWrite()}
							</Button>
						{:else}
							<Button type="submit" disabled={submitting || answer.trim() === ''}>
								{submitting ? m.practiceProductionSubmitting() : m.practiceProductionSubmit()}
							</Button>
						{/if}
						<Button variant="secondary" disabled={submitting} onclick={() => chooseWord(false)}>
							{m.practiceProductionSkip()}
						</Button>
						{#if !prompt.needs_save}
							<span class="key-hint">{m.practiceProductionKeyHint()}</span>
						{/if}
					</div>
				{:else if card.kind === 'shadow'}
					<div class="actions">
						{#if takeUrl && recordPhase !== 'recording'}
							{#if shadowAttemptId !== ''}
								<Button type="submit" disabled={submitting}>
									{m.practiceCheckButton()}
								</Button>
							{:else if recordPhase === 'scoring'}
								<Button disabled>
									{m.practiceVideoScoring()}
								</Button>
							{/if}
							<Button variant="secondary" disabled={submitting || recordPhase === 'scoring'} onclick={toggleRecording}>
								{m.practiceVideoRecordAgain()}
							</Button>
						{:else}
							<RecordButton
								recording={recordPhase === 'recording'}
								disabled={recordPhase === 'scoring'}
								label={recordPhase === 'recording'
									? m.practiceVideoRecordStop()
									: m.practiceVideoRecord()}
								onclick={toggleRecording}
							/>
							<span class="rec-hint">
								{recordPhase === 'recording'
									? m.practiceVideoRecordStop()
									: recordPhase === 'scoring'
										? m.practiceVideoScoring()
										: m.practiceVideoRecord()}
							</span>
						{/if}
						<Button
							variant="secondary"
							disabled={submitting || recordPhase === 'recording' || recordPhase === 'scoring'}
							onclick={skipShadow}
						>
							{m.practiceProductionSkip()}
						</Button>
					</div>
				{:else}
					<div class="actions">
						{#if !isChoice(card.kind)}
							<Button type="submit" disabled={submitting || answer.trim() === ''}>
								{m.practiceCheckButton()}
							</Button>
						{/if}
						<Button variant="secondary" disabled={submitting} onclick={() => submit(true)}>
							{m.practiceGiveUpButton()}
						</Button>
						<span class="key-hint">{card.kind === 'dictation' ? m.dictationKeyHint() : m.practiceVideoKeyHint()}</span>
					</div>
				{/if}
			</form>
		{:else if waiting}
			<div class="column waiting">
				<p class="quiet">{m.practiceVideoPreparing()}</p>
				<div class="actions">
					<Button variant="secondary" onclick={() => invalidateAll()}>
						{m.practiceProductionCheckAgain()}
					</Button>
				</div>
			</div>
		{:else}
			<div class="column complete" bind:this={completeEl}>
				<div class="complete-head">
					<span class="complete-eyebrow">{m.practiceVideoCompleteEyebrow()}</span>
					{#if set.excerpt?.hasAudio}
						<span class="complete-range">
							{m.practiceVideoRecapExcerpt({
								range: formatClockRange(set.excerpt.startMillis, set.excerpt.endMillis)
							})}
						</span>
					{/if}
				</div>
				<p class="complete-score">
					<span class="complete-num">{shownScore ?? gradedCorrect}</span><span class="complete-of"
						>/{gradedCount}</span
					>
					{#if recap?.summary && recap.summary.movesUp > 0}
						<span class="complete-up">↑{recap.summary.movesUp}</span>
					{/if}
				</p>
				<div class="complete-arc" bind:this={completeArcEl}>
					<SessionArc items={arcItems} size="chain" variant="historical" />
				</div>

				<div class="complete-stats" data-reveal>
					<span class="complete-stat">
						<span class="stat-label">{m.practiceVideoBestStreak()}</span>
						<b>{bestStreak}</b>
					</span>
					{#if recap && recap.pronScore >= 0}
						<span class="complete-stat">
							<span class="stat-label">{m.practiceVideoRecapPronunciation()}</span>
							<b>{recap.pronScore}</b>
							{#if recap.pronDelta > 0}
								<span class="delta up">↑{recap.pronDelta}</span>
							{:else if recap.pronDelta < 0}
								<span class="delta down">↓{-recap.pronDelta}</span>
							{/if}
						</span>
					{/if}
					{#if movedWords.length > 0}
						<span class="complete-stat">
							<span class="stat-label">{m.practiceVideoWordsMoved()}</span>
							<b class="moved-word">{movedWords[0].lemma}</b>
							<span class="delta up">↑{movedWords.length > 1 ? ` +${movedWords.length - 1}` : ''}</span>
						</span>
					{/if}
				</div>

				{#if sentences.length > 0}
					<div class="complete-sentences" data-reveal>
						<p class="prompt-label">{m.practiceVideoCompleteSentences()}</p>
						{#each sentences as sentence (sentence.id)}
							<div class="sentence">
								<div class="sentence-head">
									{#if sentence.lemma}
										<span class="roster-chip">{sentence.lemma}</span>
									{/if}
									{#if sentence.points >= 0}
										<span class="sentence-points">{sentence.points} / 5</span>
									{/if}
								</div>
								<p class="sentence-text">
									{#if sentence.slice}<TargetText source={sentence.slice} />{:else}{sentence.text}{/if}
								</p>
								{#if sentence.coach}
									<p class="sentence-coach" class:pending={sentence.pending}>{sentence.coach}</p>
								{/if}
							</div>
						{/each}
					</div>
				{/if}

				{#if showRoster}
					{@const learned = roster.filter((word) => word.status === 'learned')}
					{@const unfinished = roster.filter((word) => word.status !== 'learned')}
					<div class="complete-roster" data-reveal>
						<p class="prompt-label">{m.practiceVideoRosterLabel()}</p>
						{#if learned.length > 0}
							<div class="roster-row">
								<span class="roster-label">{m.practiceVideoRosterLearned()}</span>
								{#each learned as word (word.userWordId)}
									<span class="roster-chip learned" title={word.gloss}>{word.lemma}</span>
								{/each}
							</div>
						{/if}
						{#if unfinished.length > 0}
							<div class="roster-row">
								<span class="roster-label">{m.practiceVideoRosterKeepPracticing()}</span>
								{#each unfinished as word (word.userWordId)}
									<span class="roster-chip unfinished" title={word.gloss}>{word.lemma}</span>
								{/each}
							</div>
						{/if}
					</div>
				{/if}

				<div class="complete-passage" data-reveal>
					<p class="prompt-label">{m.practiceVideoHearAgain()}</p>
					<p class="passage">
						{#if set.excerpt}<TargetText
								tokenStart={set.excerpt.tokenStart}
								tokenEnd={set.excerpt.tokenEnd}
								fallback={set.excerpt.text}
							/>{/if}
					</p>
					{#if set.excerpt?.hasAudio}
						<div class="audio-context">
							<AudioContextPlayer
								textId={set.textId}
								tokenStart={set.excerpt.tokenStart}
								tokenEnd={set.excerpt.tokenEnd}
								onPlayback={() =>
									captureAnalytics('practice excerpt replayed', { language: set.language, stage: 'closing' })}
							/>
						</div>
					{/if}
				</div>

				<div class="actions" data-reveal>
					<Button href={recapHref}>{m.practiceVideoSeeRecap()}</Button>
					<Button variant="secondary" href={resumeHref}>{m.practiceVideoBackToVideo()}</Button>
				</div>
			</div>
		{/if}
	</div>

	{#if total > 0 && !finished}
		<footer class="session-footer">
			<div class="session-stats">
				<span class="stat streak">
					<span class="stat-label">{m.practiceStreakLabel()}</span>
					<span class="streak-count" bind:this={streakCountEl}>{combo}</span>
					<span class="meter" aria-hidden="true" bind:this={meterEl}>
						{#each streakBars as height, i (i)}
							<span class="bar" class:newest={i === streakBars.length - 1} style={`height: ${height}px`}></span>
						{/each}
					</span>
				</span>
				<span class="stat">
					{m.practiceAccuracyLabel()}
					<span class="stat-value">{accuracy === null ? '—' : `${accuracy}%`}</span>
				</span>
				<button type="button" class="sound-toggle" aria-pressed={soundOn} onclick={toggleSound}>
					{soundOn ? m.practiceSoundOn() : m.practiceSoundOff()}
				</button>
			</div>
			<div class="practice-settings"><StudySettings hasAccount={data.hasAccount} /></div>
		</footer>
	{/if}
</div>

<style>
	/* Full-screen runner layout. */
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
		white-space: nowrap;
	}

	.arc-spacer {
		flex: 1;
		min-width: 0;
	}

	.counter {
		font-family: var(--font-mono);
		font-size: var(--text-label-sm);
		color: var(--sub-color);
	}

	.header-controls {
		display: flex;
		align-items: center;
		gap: 6px;
	}

	.abandon {
		display: inline-flex;
		align-items: center;
		gap: 6px;
		height: 30px;
		padding: 0 10px;
		font-family: var(--font-mono);
		font-size: var(--text-label-md);
		letter-spacing: var(--tracking-label);
		text-transform: uppercase;
		color: var(--main-color);
		background: transparent;
		border: 1px solid transparent;
		border-radius: var(--radius-sm);
		white-space: nowrap;
		cursor: pointer;
	}

	.abandon:hover {
		color: var(--error-color);
		border-color: color-mix(in srgb, var(--error-color) 45%, transparent);
		background: color-mix(in srgb, var(--error-color) 8%, transparent);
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

	.column.waiting {
		align-items: center;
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

	.section-count .to-add {
		color: var(--tier-learning);
	}

	.section-count .to-review {
		color: var(--label-tense);
	}

	.again {
		color: var(--error-color);
	}

	/* The listen-first words staged for saving on Begin. Same pill shape as
	   SettingsMenu's .chip. */
	.stage-chips {
		display: flex;
		flex-wrap: wrap;
		gap: 0.4rem;
		padding: 14px 0;
		border-top: 1px solid var(--rule);
		border-bottom: 1px solid var(--rule);
	}

	.stage-chip {
		display: inline-flex;
		align-items: center;
		gap: 0.4rem;
		padding: 0.3rem 0.5rem 0.3rem 0.75rem;
		border: 1px solid var(--tier-learning);
		border-radius: var(--radius-pill);
		background: color-mix(in srgb, var(--tier-learning) 12%, transparent);
		color: var(--tier-learning);
		font-family: var(--font-body);
		font-size: var(--text-body-sm);
		font-style: italic;
		cursor: pointer;
	}

	/* A saved word kept for review: outlined in the tier colour, not filled,
	   since nothing is added to the vocabulary for it. */
	.stage-chip.review {
		border-color: var(--label-tense);
		background: none;
		color: var(--label-tense);
		font-style: normal;
	}

	.stage-chip.dropped {
		border-color: color-mix(in srgb, var(--sub-color) 45%, transparent);
		background: none;
		color: var(--sub-color);
	}

	.stage-chip.dropped .stage-lemma {
		text-decoration: line-through;
	}

	.stage-mark {
		font-family: var(--font-mono);
		font-size: var(--text-label-sm);
		font-style: normal;
		opacity: 0.8;
	}

	.quiet {
		margin: 0;
		font-family: var(--font-display);
		font-style: italic;
		color: var(--sub-color);
	}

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

	.translation {
		margin: 0;
		font-family: var(--font-body);
		font-size: var(--text-title-sm);
		line-height: 1.6;
		color: var(--sub-color);
	}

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

	.dictation-hint {
		font-family: var(--font-mono);
		font-size: var(--text-label-sm);
		color: var(--dim);
	}

	.attempt {
		font-family: var(--font-mono);
		font-size: var(--text-label-md);
		color: var(--error-color);
		text-decoration: line-through;
		text-decoration-color: color-mix(in srgb, var(--error-color) 60%, transparent);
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

	.production-answer,
	.line-answer {
		width: 100%;
		box-sizing: border-box;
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

	.production-answer {
		resize: vertical;
		min-height: 112px;
	}

	.production-answer:focus,
	.line-answer:focus {
		outline: none;
		border-color: var(--main-color);
	}

	.accent-group {
		display: flex;
		flex-direction: column;
		gap: 10px;
	}

	.accent-group.tight {
		gap: 6px;
	}

	@media (max-width: 700px) {
		.production-answer,
		.line-answer,
		.blank input {
			scroll-margin-bottom: 72px;
		}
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
		border-color: var(--success-color);
		color: var(--success-color);
		background: color-mix(in srgb, var(--success-color) 9%, transparent);
	}

	.option.wrong-option {
		border-color: var(--error-color);
		color: var(--error-color);
		background: color-mix(in srgb, var(--error-color) 7%, transparent);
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

	.actions,
	.outcome {
		display: flex;
		align-items: center;
		gap: 14px;
		flex-wrap: wrap;
	}

	.rec-hint {
		font-family: var(--font-mono);
		font-size: var(--text-label-sm);
		color: var(--sub-color);
	}

	.actions :global(.btn.next) {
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

	.outcome-pill.quiet {
		color: var(--sub-color);
		background: none;
		border-color: var(--rule);
	}

	.outcome-pill.small {
		font-size: var(--text-label-sm);
		padding: 2px 8px;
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
		padding: 0 44px;
		border-top: 1px solid var(--rule);
	}

	.stat {
		display: flex;
		align-items: center;
		gap: 7px;
	}

	.practice-settings {
		flex: 0 0 19.75rem;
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

	/* Grows from the bottom when a correct answer adds it (rewardFx). */
	.bar {
		transform-origin: bottom;
	}

	.sound-toggle {
		margin-left: auto;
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

	.header-arc {
		display: flex;
		flex: 1 1 auto;
		min-width: 0;
	}

	/* --- section interstitial --- */
	.interstitial {
		align-items: center;
		gap: 14px;
		text-align: center;
	}

	.inter-eyebrow {
		margin: 0;
		font-family: var(--font-mono);
		font-size: var(--text-label-sm);
		letter-spacing: var(--tracking-label);
		text-transform: uppercase;
		color: var(--success-color);
	}

	.inter-score {
		margin: 0;
		font-family: var(--font-display);
		font-size: var(--text-hero);
		line-height: 1;
		color: var(--text-color);
	}

	.inter-segs {
		display: flex;
		gap: 3px;
		width: 220px;
	}

	.inter-seg {
		flex: 1;
		height: 6px;
		border-radius: var(--radius-xs);
		background: var(--rule);
		transform-origin: left;
	}

	.inter-seg.correct {
		background: var(--success-color);
	}

	.inter-seg.wrong {
		background: var(--error-color);
	}

	.inter-timer {
		width: 160px;
		height: 2px;
		background: var(--rule);
	}

	.inter-timer span {
		display: block;
		height: 100%;
		background: var(--sub-color);
		transform-origin: left;
		animation: inter-countdown var(--inter-ms) linear forwards;
	}

	@keyframes inter-countdown {
		from {
			transform: scaleX(1);
		}
		to {
			transform: scaleX(0);
		}
	}

	.interstitial kbd {
		margin-left: 6px;
		font-family: var(--font-mono);
		font-size: var(--text-label-sm);
		opacity: 0.7;
	}

	/* --- set complete --- */
	.complete-head {
		display: flex;
		align-items: baseline;
		justify-content: space-between;
		gap: 12px;
		font-family: var(--font-mono);
		font-size: var(--text-label-sm);
		letter-spacing: var(--tracking-label);
		text-transform: uppercase;
	}

	.complete-eyebrow {
		color: var(--success-color);
	}

	.complete-range {
		color: var(--sub-color);
	}

	.complete-score {
		margin: 0;
		display: flex;
		align-items: baseline;
		gap: 4px;
	}

	.complete-num {
		font-family: var(--font-display);
		font-size: var(--text-hero);
		line-height: 1;
		font-variant-numeric: tabular-nums;
	}

	.complete-of {
		font-family: var(--font-display);
		font-size: var(--text-hero);
		line-height: 1;
		color: var(--sub-color);
	}

	.complete-up {
		margin-left: 14px;
		font-family: var(--font-mono);
		font-size: var(--text-body);
		font-weight: 600;
		color: var(--success-color);
	}

	.complete-arc {
		display: flex;
	}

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

	.complete-stat .moved-word {
		font-family: var(--font-body);
		font-size: var(--text-body-md);
		font-style: italic;
		font-weight: 400;
	}

	.delta {
		font-weight: 600;
	}

	.delta.up {
		color: var(--success-color);
	}

	.delta.down {
		color: var(--error-color);
	}

	.complete-roster {
		display: flex;
		flex-direction: column;
		gap: 10px;
	}

	.complete-roster .prompt-label {
		text-align: left;
	}

	.roster-row {
		display: flex;
		flex-wrap: wrap;
		align-items: baseline;
		gap: 0.4rem;
	}

	.roster-label {
		min-width: 9em;
		font-family: var(--font-mono);
		font-size: var(--text-label-sm);
		letter-spacing: var(--tracking-label);
		text-transform: uppercase;
		color: var(--dim);
	}

	.roster-chip {
		padding: 0.2rem 0.65rem;
		border: 1px solid var(--rule);
		border-radius: var(--radius-pill);
		font-family: var(--font-body);
		font-size: var(--text-body-md);
		font-style: italic;
	}

	.roster-chip.learned {
		border-color: color-mix(in srgb, var(--success-color) 55%, transparent);
		color: var(--success-color);
	}

	.roster-chip.unfinished {
		border-color: color-mix(in srgb, var(--error-color) 45%, transparent);
		color: var(--error-color);
	}

	.outcome-note.learned {
		color: var(--success-color);
	}

	.complete-sentences {
		display: flex;
		flex-direction: column;
		gap: 14px;
	}

	.complete-sentences .prompt-label {
		text-align: left;
	}

	.sentence {
		display: flex;
		flex-direction: column;
		gap: 6px;
		padding-left: 12px;
		border-left: 2px solid var(--rule);
	}

	.sentence-head {
		display: flex;
		align-items: baseline;
		gap: 10px;
	}

	.sentence-points {
		font-family: var(--font-mono);
		font-size: var(--text-label-md);
		color: var(--sub-color);
	}

	.sentence-text {
		margin: 0;
		font-family: var(--font-body);
		font-size: var(--text-title-sm);
		font-style: italic;
		color: var(--text-color);
	}

	.sentence-coach {
		margin: 0;
		font-family: var(--font-body);
		font-size: var(--text-body-md);
		line-height: 1.5;
		color: var(--sub-color);
	}

	.sentence-coach.pending {
		font-style: italic;
		opacity: 0.8;
	}

	.complete-passage {
		display: flex;
		flex-direction: column;
		gap: 10px;
	}

	.complete-passage .passage {
		font-size: var(--text-title-md);
	}

	/* Rewards keep their colour changes under reduced motion; rewardFx skips
	   the transforms, and these CSS-driven ones stop here. */
	@media (prefers-reduced-motion: reduce) {
		.inter-timer span {
			animation: none;
		}
	}

	@media (max-width: 700px) {
		header,
		.session-stats,
		.stage {
			padding-inline: 20px;
		}

		header {
			flex-wrap: wrap;
			gap: 12px;
		}

		.screen {
			min-height: 100dvh;
		}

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

		.option-key,
		.key-hint {
			display: none;
		}

		.actions,
		.outcome,
		.actions.production-actions {
			flex-direction: column;
			align-items: stretch;
			gap: 10px;
		}

		.column :global(.btn) {
			width: 100%;
			min-height: var(--control-h-touch);
		}

		.actions :global(.btn.next) {
			margin-left: 0;
		}

		.session-stats {
			flex: 0 0 auto;
			padding: 10px 20px;
		}

		.session-stats .stat {
			display: none;
		}

		.complete-num,
		.complete-of {
			font-size: var(--text-hero);
		}

		.practice-settings {
			flex: 1 1 auto;
			border-left: none;
			border-top: 1px solid color-mix(in srgb, var(--sub-color) 50%, transparent);
		}
	}
</style>
