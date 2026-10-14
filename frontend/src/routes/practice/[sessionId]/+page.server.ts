import { getVocabClient } from '$lib/server/vocabClient';
import { fail } from '@sveltejs/kit';
import { loadStudyLanguage } from '$lib/server/studyLanguage';
import type { PreviewPracticeSessionResponse } from '$lib/gen/vocab/v1/vocab_pb';
import type { Actions, PageServerLoad } from './$types';

// A legacy review set's resolved manifest. The hub no longer lists review
// sets, so this page loads its own resume state rather than the layout's.
export const load: PageServerLoad = async ({ params, locals, url }) => {
	const language = await loadStudyLanguage(locals.userId, url);
	const client = getVocabClient(locals.userId);
	const recap = await client.getPracticeSetRecap({ sessionId: params.sessionId });
	const activeSession =
		recap.found && !recap.completedAt
			? await client.getActivePracticeSession({ language }).catch(() => undefined)
			: undefined;
	return {
		recap,
		activeSession,
		nextSetPreview: undefined as PreviewPracticeSessionResponse | undefined
	};
};

export const actions: Actions = {
	getProductionAttempt: async ({ request, locals, url }) => {
		const form = await request.formData();
		const productionAttemptId = (form.get('productionAttemptId') ?? '').toString();
		if (productionAttemptId === '') return fail(400, { message: 'production attempt id is required' });

		try {
			const response = await getVocabClient(locals.userId).getProductionAttempt({
				productionAttemptId
			});
			return { attempt: response.attempt };
		} catch {
			return fail(502, { message: 'production feedback unavailable' });
		}
	}
};
