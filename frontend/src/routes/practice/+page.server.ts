import { fail } from '@sveltejs/kit';
import { getTextClient } from '$lib/server/textClient';
import { getVocabClient } from '$lib/server/vocabClient';
import { loadSavedLexemes } from '$lib/server/textProgress';
import { saveWord, saveWords, unsaveWord } from '$lib/server/wordActions';
import { defaultInputLanguage } from '$lib/languages';
import { m } from '$lib/paraglide/messages.js';
import type { Text } from '$lib/gen/text/v1/text_pb';
import { ReviewMode, type ProductionAttempt } from '$lib/gen/vocab/v1/vocab_pb';
import type { Actions, PageServerLoad } from './$types';

export const load: PageServerLoad = async ({ locals }) => {
	const client = getVocabClient(locals.userId);
	const response = await client.listDueWords({ language: defaultInputLanguage });
	return {
		cards: response.cards,
		sessionId: response.sessionId,
		sessionTotal: response.sessionTotal,
		anchorTextId: response.anchorTextId,
		anchorTitle: response.anchorTitle
	};
};

export const actions: Actions = {
	getDueCount: async ({ locals }) => {
		const client = getVocabClient(locals.userId);
		try {
			const response = await client.getDueCount({ language: defaultInputLanguage });
			return { dueCount: response.count };
		} catch {
			return fail(502, { message: m.practiceErrorGeneric() });
		}
	},

	submitAnswer: async ({ request, locals }) => {
		const form = await request.formData();
		const userWordId = (form.get('userWordId') ?? '').toString();
		const reviewCardId = (form.get('reviewCardId') ?? '').toString();
		const practiceSessionItemId = (form.get('practiceSessionItemId') ?? '').toString();
		const answer = (form.get('answer') ?? '').toString();
		const isRetry = form.get('isRetry') === 'true';
		const latencyMs = Number(form.get('latencyMs'));
		const wordContextId = (form.get('wordContextId') ?? '').toString();
		const mode = Number(form.get('mode')) as ReviewMode;

		const isContextFreeMode =
			mode === ReviewMode.RECOGNITION || mode === ReviewMode.TYPED_RECOGNITION;
		if (userWordId === '' || reviewCardId === '' || (!isContextFreeMode && wordContextId === '')) {
			return fail(400, { message: m.practiceErrorGeneric() });
		}

		const client = getVocabClient(locals.userId);
		try {
			const response = await client.submitAnswer({
				userWordId,
				reviewCardId,
				practiceSessionItemId,
				answer,
				isRetry,
				latencyMs: Number.isFinite(latencyMs) ? latencyMs : 0,
				wordContextId,
				mode: Number.isFinite(mode) ? mode : ReviewMode.RECALL
			});

			let contextText: Text | undefined;
			let savedSenses: Record<string, string> = {};
			if (response.contextTextId !== '') {
				try {
					const textResponse = await getTextClient(locals.userId).getText({
						textId: response.contextTextId
					});
					contextText = textResponse.text;

					if (contextText && contextText.tokens.length > 0) {
						savedSenses = await loadSavedLexemes(locals.userId, contextText.tokens);
					}
				} catch {
					// The answer is already committed. Context review is best-effort
					// and should not turn a successful grade into an error.
				}
			}

			return {
				result: response.result,
				correctAnswer: response.correctAnswer,
				word: response.word,
				contextText,
				contextTokenPosition: response.contextTokenPosition,
				savedSenses
			};
		} catch {
			return fail(502, { message: m.practiceErrorGeneric() });
		}
	},

	submitProduction: async ({ request, locals }) => {
		const form = await request.formData();
		const productionAttemptId = (form.get('productionAttemptId') ?? '').toString();
		const practiceSessionItemId = (form.get('practiceSessionItemId') ?? '').toString();
		if (productionAttemptId === '' || practiceSessionItemId === '') {
			return fail(400, { message: m.practiceErrorGeneric() });
		}
		try {
			const response = await getVocabClient(locals.userId).submitProduction({
				productionAttemptId,
				practiceSessionItemId,
				answer: (form.get('answer') ?? '').toString(),
				feedbackLanguage: (form.get('feedbackLanguage') ?? 'en').toString(),
				skipped: form.get('skipped') === 'true'
			});
			return { attempt: response.attempt as ProductionAttempt | undefined };
		} catch {
			return fail(502, { message: m.practiceErrorGeneric() });
		}
	},

	getProductionAttempt: async ({ request, locals }) => {
		const form = await request.formData();
		const productionAttemptId = (form.get('productionAttemptId') ?? '').toString();
		if (productionAttemptId === '') {
			return fail(400, { message: m.practiceErrorGeneric() });
		}
		try {
			const response = await getVocabClient(locals.userId).getProductionAttempt({
				productionAttemptId
			});
			return { attempt: response.attempt as ProductionAttempt | undefined };
		} catch {
			return fail(502, { message: m.practiceErrorGeneric() });
		}
	},

	saveWord,
	saveWords,
	unsaveWord
};
