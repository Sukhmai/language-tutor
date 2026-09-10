import { getVocabClient } from '$lib/server/vocabClient';
import { fail } from '@sveltejs/kit';
import type { Actions, PageServerLoad } from './$types';

// The finished set's resolved manifest.
export const load: PageServerLoad = async ({ params, locals }) => {
	const client = getVocabClient(locals.userId);
	const recap = await client.getPracticeSetRecap({ sessionId: params.sessionId });
	return { recap };
};

export const actions: Actions = {
	getProductionAttempt: async ({ request, locals }) => {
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
