import { getTextClient } from '$lib/server/textClient';
import { getVocabClient } from '$lib/server/vocabClient';
import type { Text, Token } from '$lib/gen/text/v1/text_pb';
import { sliceTokens, type TextContextData } from '$lib/textContext';

export type TextProgress = {
	text: Text;
	savedSenses: Record<string, string>;
};

/**
 * The saved-vocabulary status of every word occurring in `tokens`, keyed by
 * lexeme id so it lines up with vocabularyKey() on the client.
 *
 * Shared rather than inlined per caller: this predicate has to stay identical
 * to buildLexemeIndex's, or the study panel's denominators stop matching the
 * underlines. /practice used to carry its own copy.
 */
export async function loadSavedLexemes(
	userId: string,
	tokens: Token[]
): Promise<Record<string, string>> {
	const lexemeIDs = [
		...new Set(
			tokens.filter((token) => token.pos !== 'PUNCT' && token.lexemeId !== '').map((token) => token.lexemeId)
		)
	];
	if (lexemeIDs.length === 0) return {};
	return (await getVocabClient(userId).getSavedLexemes({ lexemeIds: lexemeIDs })).statuses;
}

/**
 * Loads a text once for a page (see $lib/textContext): one getText, one
 * getSavedLexemes. Offsets are rebased onto the window's slice of the text;
 * `position` is untouched so saves and inspections still address the stored
 * text. Null when the text can't be loaded or has no tokens in the window
 * (callers then render plain text). The window is inclusive on both ends.
 */
export async function loadTextContext(
	userId: string,
	textId: string,
	window: { tokenStart: number; tokenEnd: number }
): Promise<TextContextData | null> {
	try {
		const { text } = await getTextClient(userId).getText({ textId });
		const slice = text ? sliceTokens(text.content, text.tokens, window.tokenStart, window.tokenEnd) : null;
		if (!slice) return null;
		const savedSenses = await loadSavedLexemes(userId, slice.tokens);
		return { textId, ...slice, savedSenses };
	} catch {
		return null;
	}
}

/** Fetches one text and the saved-word state needed by its token hovers. */
export async function loadTextProgress(userId: string, textId: string): Promise<TextProgress | null> {
	try {
		const response = await getTextClient(userId).getText({ textId });
		if (!response.text) return null;

		const savedSenses = await loadSavedLexemes(userId, response.text.tokens);

		return { text: response.text, savedSenses };
	} catch {
		return null;
	}
}
