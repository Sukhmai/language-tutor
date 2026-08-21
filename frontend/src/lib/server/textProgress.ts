import { getTextClient } from '$lib/server/textClient';
import { getVocabClient } from '$lib/server/vocabClient';
import type { Text } from '$lib/gen/text/v1/text_pb';

export type TextProgress = {
	text: Text;
	savedSenses: Record<string, string>;
};

/** Fetches one text and the saved-word state needed by its token hovers. */
export async function loadTextProgress(userId: string, textId: string): Promise<TextProgress | null> {
	try {
		const response = await getTextClient(userId).getText({ textId });
		if (!response.text) return null;

		let savedSenses: Record<string, string> = {};
		const senseIDs = [
			...new Set(
				response.text.tokens
					.filter((token) => token.pos !== 'PUNCT' && token.lexemeSenseId !== '')
					.map((token) => token.lexemeSenseId)
			)
		];
		if (senseIDs.length > 0) {
			savedSenses = (await getVocabClient(userId).getSavedSenses({
				lexemeSenseIds: senseIDs
			})).statuses;
		}

		return { text: response.text, savedSenses };
	} catch {
		return null;
	}
}
