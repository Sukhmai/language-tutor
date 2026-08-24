import { getTextClient } from '$lib/server/textClient';
import { getVocabClient } from '$lib/server/vocabClient';
import type { Text, Token } from '$lib/gen/text/v1/text_pb';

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
