export const ANSWER_WINDOW_MS = 10_000;
export const FINAL_BUZZ_GRACE_MS = 2_000;
export const DEFAULT_WPM = 180;
export const MIN_WPM = 120;
export const MAX_WPM = 300;

export type TriviaClock = {
	phase: 'reading' | 'grace' | 'answer';
	revealedWords: number;
	totalWords: number;
	sentenceEnds: number[];
	wordCredit: number;
	graceMs: number;
	answerMs: number;
};

export type ClockEvent = 'none' | 'reveal' | 'no_buzz' | 'timeout';

export function clampWpm(value: number): number {
	return Math.min(MAX_WPM, Math.max(MIN_WPM, Math.round(value || DEFAULT_WPM)));
}

export function initialTriviaClock(clues: string[]): TriviaClock {
	let total = 0;
	const sentenceEnds = clues.map((clue) => (total += words(clue).length));
	return { phase: 'reading', revealedWords: 0, totalWords: total, sentenceEnds, wordCredit: 0, graceMs: FINAL_BUZZ_GRACE_MS, answerMs: ANSWER_WINDOW_MS };
}

export function advanceTriviaClock(clock: TriviaClock, elapsedMs: number, wpm = DEFAULT_WPM, visible = true): [TriviaClock, ClockEvent] {
	if (!visible || elapsedMs <= 0) return [clock, 'none'];
	if (clock.phase === 'answer') {
		const answerMs = Math.max(0, clock.answerMs - elapsedMs);
		return [{ ...clock, answerMs }, answerMs === 0 ? 'timeout' : 'none'];
	}
	if (clock.phase === 'grace') {
		const graceMs = Math.max(0, clock.graceMs - elapsedMs);
		return [{ ...clock, graceMs }, graceMs === 0 ? 'no_buzz' : 'none'];
	}
	const credit = clock.wordCredit + (elapsedMs * clampWpm(wpm)) / 60_000;
	const revealCount = Math.floor(credit);
	if (revealCount === 0) return [{ ...clock, wordCredit: credit }, 'none'];
	const revealedWords = Math.min(clock.totalWords, clock.revealedWords + revealCount);
	const finished = revealedWords >= clock.totalWords;
	return [{ ...clock, phase: finished ? 'grace' : 'reading', revealedWords, wordCredit: credit - revealCount }, 'reveal'];
}

export function buzz(clock: TriviaClock): TriviaClock {
	if (clock.phase === 'answer') return clock;
	return { ...clock, phase: 'answer', answerMs: ANSWER_WINDOW_MS };
}

export function sentenceIndex(clock: TriviaClock): number {
	const index = clock.sentenceEnds.findIndex((end) => clock.revealedWords <= end);
	return Math.min(4, Math.max(1, index < 0 ? clock.sentenceEnds.length : index + 1));
}

export function revealedClues(clues: string[], count: number): string[] {
	let remaining = count;
	const result: string[] = [];
	for (const clue of clues) {
		const clueWords = words(clue);
		if (remaining <= 0) break;
		result.push(clueWords.slice(0, remaining).join(' '));
		remaining -= clueWords.length;
	}
	return result;
}

function words(value: string): string[] { return value.trim().split(/\s+/).filter(Boolean); }
