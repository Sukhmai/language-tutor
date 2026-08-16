import { getTextClient } from '$lib/server/textClient';
import { getVocabClient } from '$lib/server/vocabClient';
import { saveWord, unsaveWord } from '$lib/server/wordActions';
import type { Actions, PageServerLoad } from './$types';

export const load: PageServerLoad = async ({ url, parent, locals }) => {
	const { threads } = await parent();

	const selectedId = url.searchParams.get('id');
	// threads only carry a preview, not full token data, so the selected (or
	// default, most-recent) text is always fetched directly here.
	const defaultTextId = threads.find((t) => t.kind === 'text')?.textId;
	const textId = selectedId ?? defaultTextId;

	let text = null;
	if (textId) {
		const client = getTextClient(locals.userId);
		const response = await client.getText({ textId });
		text = response.text ?? null;
	}

	let savedWords: Record<string, string> = {};
	if (text && text.tokens.length > 0) {
		const lemmas = [...new Set(text.tokens.filter((t) => t.pos !== 'PUNCT').map((t) => t.lemma))];
		if (lemmas.length > 0) {
			const vocabClient = getVocabClient(locals.userId);
			const response = await vocabClient.getSavedLemmas({ language: text.language, lemmas });
			savedWords = response.statuses;
		}
	}

	return { text, savedWords };
};

export const actions: Actions = { saveWord, unsaveWord };
