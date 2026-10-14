import { fail } from '@sveltejs/kit';
import { getVocabClient } from '$lib/server/vocabClient';
import { loadStudyLanguage } from '$lib/server/studyLanguage';
import { m } from '$lib/paraglide/messages.js';
import type { Actions, PageServerLoad } from './$types';

export const load: PageServerLoad = async ({ locals, url }) => {
	const language = await loadStudyLanguage(locals.userId, url);
	const client = getVocabClient(locals.userId);
	const [response, stats] = await Promise.all([
		client.startVocabProbe({ language }),
		// The meter's y-axis: the same CEFR markers the /vocab dashboard plots. Without
		// them the meter just stays hidden, so a stats failure must not block the check.
		client.getVocabStats({ language }).catch(() => undefined)
	]);
	return {
		sessionId: response.sessionId,
		items: response.items,
		totalRounds: response.totalRounds,
		markers: stats?.stats?.cefrMarkers ?? []
	};
};

export const actions: Actions = {
	// Live, never-persisted estimate for the fill meter. Failure is silent to the
	// user: the meter just keeps its last value until the next answer.
	estimate: async ({ request, locals, url }) => {
		const language = await loadStudyLanguage(locals.userId, url);
		const form = await request.formData();
		const sessionId = (form.get('sessionId') ?? '').toString();
		const itemIds = form.getAll('itemId').map((v) => v.toString());
		const knowns = form.getAll('known').map((v) => v === 'true');
		if (sessionId === '' || itemIds.length !== knowns.length) {
			return fail(400, { message: m.assessmentErrorGeneric() });
		}

		try {
			const response = await getVocabClient(locals.userId).estimateVocabProbe({
				language,
				sessionId,
				responses: itemIds.map((itemId, i) => ({ itemId, known: knowns[i] }))
			});
			return { ability: response.ability, fakeClaims: response.fakeClaims };
		} catch {
			return fail(502, { message: m.assessmentErrorGeneric() });
		}
	},

	submitProbe: async ({ request, locals, url }) => {
		const language = await loadStudyLanguage(locals.userId, url);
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
				language,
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
