import type { LineWordResult } from './grading';

export type WordTiming = { surface: string; startMillis: number; endMillis: number };
export type Span = { start: number; end: number };

export type DictationSummary = {
	heard: number;
	total: number;
	accent: number;
	missed: number;
	wrong: number;
	extra: number;
	/** correct: nothing off. accents: passed, but with accent or typo slips. missed: not passed. */
	pill: 'correct' | 'accents' | 'missed';
};

/** Counts for the summary row. `passed` is the grader's verdict, not recomputed here. */
export function summarize(words: LineWordResult[], extras: string[], passed: boolean): DictationSummary {
	const count = (status: LineWordResult['status']) => words.filter((w) => w.status === status).length;
	const accent = count('near');
	const missed = count('miss');
	const wrong = count('wrong');
	return {
		heard: count('hit') + accent,
		total: words.length,
		accent,
		missed,
		wrong,
		extra: extras.length,
		pill: !passed ? 'missed' : accent > 0 ? 'accents' : 'correct'
	};
}

function key(word: string): string {
	return word
		.normalize('NFD')
		.replace(/\p{M}/gu, '')
		.toLowerCase()
		.replace(/[^\p{L}\p{N}]/gu, '');
}

/**
 * For each transcript word, the index of the next candidate (in order) with the
 * same surface, ignoring case, accents and punctuation; null when none. Skipped
 * candidates are bleed from neighbouring lines or punctuation tokens.
 */
export function matchSurfaces(words: string[], surfaces: string[]): (number | null)[] {
	const keys = surfaces.map(key);
	let cursor = 0;
	return words.map((word) => {
		const at = keys.indexOf(key(word), cursor);
		if (at < 0) return null;
		cursor = at + 1;
		return at;
	});
}

/**
 * Seconds for each transcript word, matched in order against the audio's word
 * timings. The audio window is padded and can include neighbouring lines'
 * words; a transcript word with no match gets null (no marker, no click-to-hear).
 */
export function alignTimings(words: string[], timings: WordTiming[]): (Span | null)[] {
	return matchSurfaces(
		words,
		timings.map((t) => t.surface)
	).map((at) =>
		at === null ? null : { start: timings[at].startMillis / 1000, end: timings[at].endMillis / 1000 }
	);
}

/** The index of the word being spoken at time t, or -1. */
export function activeWord(spans: (Span | null)[], t: number): number {
	return spans.findIndex((s) => s !== null && t >= s.start && t < s.end);
}
