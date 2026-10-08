// Pure diagnostics for the shadowing feedback panel: turn the raw scorer
// output into "what to fix next". No Svelte, no i18n, no DOM.

export type PhonemeScore = { phoneme: string; accuracyScore: number };

export type WordScore = {
	surface: string;
	accuracyScore: number;
	errorType: string; // "none" | "mispronunciation" | "omission" | "insertion"
	phonemes?: PhonemeScore[];
};

export type FeedbackResult = {
	pronScore: number;
	accuracyScore: number;
	completenessScore: number;
	words: WordScore[];
};

export type PhonemeBucket = { phoneme: string; avg: number; count: number };

// Words the scorer heard as inserted noise aren't the learner's to fix.
const scoredWords = (words: WordScore[]) => words.filter((w) => w.errorType !== 'insertion');

/**
 * The worst recurring sounds: every phoneme bucketed by symbol across the
 * scored words, keeping the ≤3 with a low average that showed up more than
 * once (a single bad token is noise, a pattern is a lesson).
 */
export function worstPhonemes(words: WordScore[]): PhonemeBucket[] {
	const sums = new Map<string, { total: number; count: number }>();
	for (const w of scoredWords(words)) {
		for (const p of w.phonemes ?? []) {
			const e = sums.get(p.phoneme) ?? { total: 0, count: 0 };
			e.total += p.accuracyScore;
			e.count += 1;
			sums.set(p.phoneme, e);
		}
	}
	return [...sums.entries()]
		.map(([phoneme, { total, count }]) => ({ phoneme, avg: total / count, count }))
		.filter((b) => b.avg < 60 && b.count >= 2)
		.sort((a, b) => a.avg - b.avg)
		.slice(0, 3);
}

/** Every sound whose average score needs attention, including one-off sounds.
 * Unlike `worstPhonemes`, this is for the complete diagnostic readout rather
 * than selecting a single coaching priority. */
export function weakPhonemes(words: WordScore[]): PhonemeBucket[] {
	const sums = new Map<string, { total: number; count: number }>();
	for (const w of scoredWords(words)) {
		for (const p of w.phonemes ?? []) {
			const e = sums.get(p.phoneme) ?? { total: 0, count: 0 };
			e.total += p.accuracyScore;
			e.count += 1;
			sums.set(p.phoneme, e);
		}
	}
	return [...sums.entries()]
		.map(([phoneme, { total, count }]) => ({ phoneme, avg: total / count, count }))
		.filter((bucket) => bucket.avg < 70)
		.sort((a, b) => a.avg - b.avg || b.count - a.count);
}

/** Words worth a second look: low accuracy, or any non-"none" error type. */
export function missedWords(words: WordScore[]): WordScore[] {
	return scoredWords(words).filter((w) => w.accuracyScore < 70 || w.errorType !== 'none');
}

/** Colour band for a 0–100 accuracy score, shared by word and phoneme marks. */
export function scoreClass(score: number): 'good' | 'fair' | 'poor' {
	if (score >= 80) return 'good';
	if (score >= 60) return 'fair';
	return 'poor';
}
