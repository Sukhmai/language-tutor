import { fail } from '@sveltejs/kit';
import { getVocabClient } from '$lib/server/vocabClient';
import { defaultInputLanguage } from '$lib/languages';
import { m } from '$lib/paraglide/messages.js';
import { ReviewMode } from '$lib/gen/vocab/v1/vocab_pb';
import type { Actions, PageServerLoad } from './$types';

export const load: PageServerLoad = async ({ locals }) => {
	const client = getVocabClient(locals.userId);
	const response = await client.listDueWords({ language: defaultInputLanguage });
	return { cards: response.cards };
};

export const actions: Actions = {
	refreshDue: async ({ locals }) => {
		const client = getVocabClient(locals.userId);
		try {
			const response = await client.listDueWords({ language: defaultInputLanguage });
			return { cards: response.cards };
		} catch {
			return fail(502, { message: m.practiceErrorGeneric() });
		}
	},

	submitAnswer: async ({ request, locals }) => {
		const form = await request.formData();
		const userWordId = (form.get('userWordId') ?? '').toString();
		const reviewCardId = (form.get('reviewCardId') ?? '').toString();
		const answer = (form.get('answer') ?? '').toString();
		const isRetry = form.get('isRetry') === 'true';
		const latencyMs = Number(form.get('latencyMs'));
		const wordContextId = (form.get('wordContextId') ?? '').toString();
		const mode = Number(form.get('mode')) as ReviewMode;

		if (userWordId === '' || reviewCardId === '' || (mode !== ReviewMode.REVIEW_MODE_RECOGNITION && wordContextId === '')) {
			return fail(400, { message: m.practiceErrorGeneric() });
		}

		const client = getVocabClient(locals.userId);
		try {
			const response = await client.submitAnswer({
				userWordId,
				reviewCardId,
				answer,
				isRetry,
				latencyMs: Number.isFinite(latencyMs) ? latencyMs : 0,
				wordContextId,
				mode: Number.isFinite(mode) ? mode : ReviewMode.RECALL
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
