// Pure diagnostics for the shadowing feedback panel: turn the raw scorer
// output into "what to fix next". No Svelte, no i18n, no DOM — `takeaway`
// returns a paraglide message key plus params so `ShadowFocus` localises it.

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

export type FeedbackProsody = {
	paceRatio: number;
	rhythmScore: number;
	intonationScore: number;
} | null;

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

export type Takeaway = { key: string; params: Record<string, string | number | string[]> };

/**
 * One prioritised coaching line. Earlier rules win: structural problems
 * (skipped words) before sound problems before delivery (pace, pitch) before
 * a single shaky word, with a positive fallback.
 */
export function takeaway(result: FeedbackResult, prosody: FeedbackProsody): Takeaway {
	const words = scoredWords(result.words);

	// 1. Skipped words.
	const omitted = words.filter((w) => w.errorType === 'omission').map((w) => w.surface);
	if (result.completenessScore < 85 && omitted.length > 0) {
		return { key: 'shadowTakeawaySkipped', params: { words: omitted } };
	}

	// 2. A sound that's badly off across more than one word.
	const worst = worstPhonemes(result.words).filter((b) => b.avg < 50);
	if (worst.length > 0) {
		return { key: 'shadowTakeawayPhoneme', params: { sound: worst[0].phoneme, count: worst[0].count } };
	}

	// 3. Pace well away from the native tempo (ratio = learner / native).
	if (prosody && Math.abs(1 - prosody.paceRatio) > 0.25) {
		return { key: 'shadowTakeawayPace', params: { dir: prosody.paceRatio < 1 ? 'faster' : 'slower' } };
	}

	// 4. Flat delivery — scored, but low.
	if (prosody && prosody.intonationScore > 0 && prosody.intonationScore < 50) {
		return { key: 'shadowTakeawayPitch', params: {} };
	}

	// 5. One weak word to retry.
	const weakest = [...words].sort((a, b) => a.accuracyScore - b.accuracyScore)[0];
	if (weakest && weakest.accuracyScore < 60) {
		return {
			key: 'shadowTakeawayRetry',
			params: { word: weakest.surface, score: Math.round(weakest.accuracyScore) }
		};
	}

	// 6. Nothing stands out — say so.
	return { key: 'shadowTakeawaySolid', params: { score: Math.round(result.pronScore) } };
}

/** Colour band for a 0–100 accuracy score, shared by word and phoneme marks. */
export function scoreClass(score: number): 'good' | 'fair' | 'poor' {
	if (score >= 80) return 'good';
	if (score >= 60) return 'fair';
	return 'poor';
}
