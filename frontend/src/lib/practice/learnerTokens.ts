import type { Token } from '$lib/gen/text/v1/text_pb';
import type { TextSlice } from '$lib/textContext';

// The analyzer's tokens for a sentence the learner wrote, as the grading job
// stored them in the attempt's response JSON (backend: learnerTokensJSON).
// They are word-level hover data only: the sentence is not a stored text, so
// there is no position or lexeme, and they render read-only (TargetText `source`).
type StoredToken = {
	surface?: string;
	lemma?: string;
	pos?: string;
	tense?: string;
	mood?: string;
	person?: string;
	number?: string;
	start?: number;
	end?: number;
	translation?: string;
};

/** Null when the attempt carries no tokens (not graded yet, or graded before they were kept). */
export function learnerSlice(answer: string, stored: unknown): TextSlice | null {
	if (answer === '' || !Array.isArray(stored) || stored.length === 0) return null;
	const tokens = (stored as StoredToken[]).map(
		(t, position) =>
			({
				surface: t.surface ?? '',
				lemma: t.lemma ?? '',
				pos: t.pos ?? '',
				tense: t.tense ?? '',
				mood: t.mood ?? '',
				person: t.person ?? '',
				number: t.number ?? '',
				start: t.start ?? 0,
				end: t.end ?? 0,
				translation: t.translation ?? '',
				altTranslations: [],
				frequencyRank: 0,
				lexemeId: '',
				position
			}) as unknown as Token
	);
	// Offsets that don't land inside the sentence (a corrupt row) would garble the
	// text; render it plain instead.
	if (tokens.some((t) => t.start < 0 || t.end > answer.length || t.end < t.start)) return null;
	return { content: answer, tokens };
}
