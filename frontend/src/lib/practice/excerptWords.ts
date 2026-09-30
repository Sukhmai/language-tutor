import type { Token } from '../gen/text/v1/text_pb';
import { vocabularyKey } from '../textReport';

// The listen-first screen stages at most this many of the excerpt's new
// words: they are saved on Begin and become the set's roster, so this
// matches videopractice.MaxNewWords.
export const MAX_STAGED_WORDS = 4;

// The parts of speech a set builds word items from (video_practice_plan.go),
// so every staged word is one the set can practise.
const STAGEABLE_POS = new Set(['NOUN', 'VERB', 'ADJ', 'ADV']);

/** One word the learner can stage: its vocabulary key and the first
 * occurrence in the excerpt, which is the token position saved on Begin. */
export type StageWord = { key: string; lemma: string; position: number };

/** Whether a token can be staged at all: a content word the learner hasn't saved. */
export function isStageable(token: Token, savedSenses: Record<string, string>): boolean {
	return STAGEABLE_POS.has(token.pos) && savedSenses[vocabularyKey(token)] === undefined;
}

/**
 * The excerpt's unsaved content words, one per vocabulary key, rarest first
 * (by frequency rank; words missing from the frequency list go last, since
 * they are mostly names and noise), capped at `max`. Returned in passage
 * order so the chip strip reads like the passage.
 */
export function stageCandidates(
	tokens: Token[],
	savedSenses: Record<string, string>,
	max = MAX_STAGED_WORDS
): StageWord[] {
	const firsts = new Map<string, Token>();
	for (const token of tokens) {
		if (!isStageable(token, savedSenses)) continue;
		const key = vocabularyKey(token);
		if (!firsts.has(key)) firsts.set(key, token);
	}
	// Rank 0 means unranked; sorting by rank descending leaves those last.
	return [...firsts.entries()]
		.sort(([, a], [, b]) => b.frequencyRank - a.frequencyRank || a.position - b.position)
		.slice(0, max)
		.sort(([, a], [, b]) => a.position - b.position)
		.map(([key, token]) => ({ key, lemma: token.lemma, position: token.position }));
}
