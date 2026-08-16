import { json, error } from '@sveltejs/kit';
import { getTextClient } from '$lib/server/textClient';
import { getVocabClient } from '$lib/server/vocabClient';
import type { RequestHandler } from './$types';

// Polled by ChatReplyMessage.svelte while an assistant reply is still
// being analyzed/translated -- the same underlying GetText RPC the root
// page polls via invalidateAll, just exposed as JSON for a single message
// component instead of a full-page reload. Also returns saved-word status
// for the message's tokens, same lookup as the root page's load function,
// so HoverToken's save/unsave state works unmodified.
export const GET: RequestHandler = async ({ params, locals }) => {
	const client = getTextClient(locals.userId);
	let text;
	try {
		const response = await client.getText({ textId: params.id });
		if (!response.text) throw new Error('not found');
		text = response.text;
	} catch {
		throw error(404, 'text not found');
	}

	let savedWords: Record<string, string> = {};
	if (text.tokens.length > 0) {
		const lemmas = [...new Set(text.tokens.filter((t) => t.pos !== 'PUNCT').map((t) => t.lemma))];
		if (lemmas.length > 0) {
			const vocabClient = getVocabClient(locals.userId);
			const response = await vocabClient.getSavedLemmas({ language: text.language, lemmas });
			savedWords = response.statuses;
		}
	}

	return json({ text, savedWords });
};
