import { getTextClient } from '$lib/server/textClient';
import { getVocabClient } from '$lib/server/vocabClient';
import type { Text } from '$lib/gen/text/v1/text_pb';

export type TextProgress = {
	text: Text;
	savedWords: Record<string, string>;
};

/** Fetches one text and the saved-word state needed by its token hovers. */
export async function loadTextProgress(userId: string, textId: string): Promise<TextProgress | null> {
	try {
		const response = await getTextClient(userId).getText({ textId });
		if (!response.text) return null;

		let savedWords: Record<string, string> = {};
		const lemmas = [
			...new Set(
				response.text.tokens.filter((token) => token.pos !== 'PUNCT').map((token) => token.lemma)
			)
		];
		if (lemmas.length > 0) {
			savedWords = (await getVocabClient(userId).getSavedLemmas({
				language: response.text.language,
				lemmas
			})).statuses;
		}

		return { text: response.text, savedWords };
	} catch {
		return null;
	}
}
