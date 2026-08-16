import { fail } from '@sveltejs/kit';
import { getVocabClient } from '$lib/server/vocabClient';
import { defaultInputLanguage } from '$lib/languages';
import { m } from '$lib/paraglide/messages.js';
import type { Actions, PageServerLoad } from './$types';

export const load: PageServerLoad = async ({ locals }) => {
	const client = getVocabClient(locals.userId);
	const response = await client.listDueWords({ language: defaultInputLanguage });
	return { cards: response.cards };
};

export const actions: Actions = {
	submitAnswer: async ({ request, locals }) => {
		const form = await request.formData();
		const userWordId = (form.get('userWordId') ?? '').toString();
		const answer = (form.get('answer') ?? '').toString();
		const isRetry = form.get('isRetry') === 'true';
		const latencyMs = Number(form.get('latencyMs'));

		if (userWordId === '') {
			return fail(400, { message: m.practiceErrorGeneric() });
		}

		const client = getVocabClient(locals.userId);
		try {
			const response = await client.submitAnswer({
				userWordId,
				answer,
				isRetry,
				latencyMs: Number.isFinite(latencyMs) ? latencyMs : 0
			});
			return {
				result: response.result,
				correctAnswer: response.correctAnswer,
				word: response.word
			};
		} catch {
			return fail(502, { message: m.practiceErrorGeneric() });
		}
	}
};
