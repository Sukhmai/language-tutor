import { fail } from '@sveltejs/kit';
import { getTextClient } from '$lib/server/textClient';
import { getVocabClient } from '$lib/server/vocabClient';
import { m } from '$lib/paraglide/messages.js';
import type { Actions, PageServerLoad } from './$types';

export const load: PageServerLoad = async ({ url, parent, locals }) => {
	const { texts } = await parent();

	const selectedId = url.searchParams.get('id');
	let selected = selectedId ? (texts.find((t) => t.id === selectedId) ?? null) : null;
	if (selectedId && !selected) {
		// Selected text fell outside the fetched page -- fetch it directly.
		const client = getTextClient(locals.userId);
		const response = await client.getText({ textId: selectedId });
		selected = response.text ?? null;
	}

	const text = selected ?? texts[0] ?? null;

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

export const actions: Actions = {
	saveWord: async ({ request, locals }) => {
		const form = await request.formData();
		const textId = (form.get('textId') ?? '').toString();
		const tokenPosition = Number(form.get('tokenPosition'));

		if (textId === '' || !Number.isInteger(tokenPosition)) {
			return fail(400, { message: m.saveWordErrorGeneric() });
		}

		const client = getVocabClient(locals.userId);
		try {
			await client.saveWord({ textId, tokenPosition });
		} catch {
			return fail(502, { message: m.saveWordErrorGeneric() });
		}

		return { saved: true };
	},

	unsaveWord: async ({ request, locals }) => {
		const form = await request.formData();
		const textId = (form.get('textId') ?? '').toString();
		const tokenPosition = Number(form.get('tokenPosition'));

		if (textId === '' || !Number.isInteger(tokenPosition)) {
			return fail(400, { message: m.saveWordErrorGeneric() });
		}

		const client = getVocabClient(locals.userId);
		try {
			await client.removeWord({ textId, tokenPosition });
		} catch {
			return fail(502, { message: m.saveWordErrorGeneric() });
		}

		return { saved: false };
	}
};
