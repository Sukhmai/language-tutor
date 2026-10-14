import { fail, redirect } from '@sveltejs/kit';
import { getVocabClient } from '$lib/server/vocabClient';
import { saveWord, unsaveWord, resetWord } from '$lib/server/wordActions';
import { loadStudyLanguage } from '$lib/server/studyLanguage';
import { m } from '$lib/paraglide/messages.js';
import { ReviewMode, type ProductionAttempt } from '$lib/gen/vocab/v1/vocab_pb';
import type { Actions, PageServerLoad } from './$types';

export const load: PageServerLoad = async ({ locals, url }) => {
	const language = await loadStudyLanguage(locals.userId, url);
	const client = getVocabClient(locals.userId);
	const active = await client.getActivePracticeSession({ language });
	if (!active.active) redirect(303, '/practice');
	const response = await client.listDueWords({ language });
	return {
		cards: response.cards,
		sessionId: response.sessionId,
		sessionTotal: response.sessionTotal,
		anchorTextId: response.anchorTextId,
		anchorTitle: response.anchorTitle
	};
};

export const actions: Actions = {
	submitAnswer: async ({ request, locals, url }) => {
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

			// The source passage for the post-answer view is not fetched here:
			// the client prefetches it while the card is on screen, so the
			// grade never waits on a whole-text load.
			return {
				result: response.result,
				correctAnswer: response.correctAnswer,
				word: response.word,
				contextTextId: response.contextTextId,
				contextTokenPosition: response.contextTokenPosition
			};
		} catch {
			return fail(502, { message: m.practiceErrorGeneric() });
		}
	},

	submitProduction: async ({ request, locals, url }) => {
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

	saveWord,
	unsaveWord,
	resetWord
};
