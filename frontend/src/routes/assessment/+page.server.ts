import { fail } from '@sveltejs/kit';
import { getVocabClient } from '$lib/server/vocabClient';
import { defaultInputLanguage } from '$lib/languages';
import { m } from '$lib/paraglide/messages.js';
import type { Actions, PageServerLoad } from './$types';

export const load: PageServerLoad = async ({ locals }) => {
	const client = getVocabClient(locals.userId);
	const response = await client.startVocabProbe({ language: defaultInputLanguage });
	return {
		sessionId: response.sessionId,
		items: response.items
	};
};

export const actions: Actions = {
	submitProbe: async ({ request, locals }) => {
		const form = await request.formData();
		const sessionId = (form.get('sessionId') ?? '').toString();
		const itemIds = form.getAll('itemId').map((v) => v.toString());
		const knowns = form.getAll('known').map((v) => v === 'true');

		if (sessionId === '' || itemIds.length === 0 || itemIds.length !== knowns.length) {
			return fail(400, { message: m.assessmentErrorGeneric() });
		}

		const client = getVocabClient(locals.userId);
		try {
			const response = await client.submitVocabProbe({
				language: defaultInputLanguage,
				sessionId,
				responses: itemIds.map((itemId, i) => ({ itemId, known: knowns[i] }))
			});
			return {
				ability: response.ability,
				newlyKnownWords: response.newlyKnownWords,
				nextRoundItems: response.nextRoundItems
			};
		} catch {
			return fail(502, { message: m.assessmentErrorGeneric() });
		}
	}
};
