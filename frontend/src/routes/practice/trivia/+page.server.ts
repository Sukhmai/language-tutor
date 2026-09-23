import { fail } from '@sveltejs/kit';
import { defaultInputLanguage } from '$lib/languages';
import { getTriviaClient } from '$lib/server/triviaClient';
import type { Actions, PageServerLoad } from './$types';

export const load: PageServerLoad = async ({ locals }) => {
	const { run } = await getTriviaClient(locals.userId).startTriviaRun({ language: defaultInputLanguage });
	if (!run) throw new Error('Trivia service did not return a run');
	return { run };
};

export const actions: Actions = {
	submit: async ({ request, locals }) => {
		const form = await request.formData();
		const runId = String(form.get('runId') ?? '');
		const itemId = String(form.get('itemId') ?? '');
		const responseKind = String(form.get('responseKind') ?? '');
		if (!runId || !itemId || !responseKind) return fail(400, { message: 'missing trivia response' });
		try {
			const { run } = await getTriviaClient(locals.userId).submitTriviaRunAnswer({
				runId,
				itemId,
				responseKind,
				answer: String(form.get('answer') ?? ''),
				sentenceIndex: Number(form.get('sentenceIndex') ?? 1),
				revealedWordOffset: Number(form.get('revealedWordOffset') ?? 0),
				responseMs: Number(form.get('responseMs') ?? 0),
				wpm: Number(form.get('wpm') ?? 180)
			});
			return { run };
		} catch {
			return fail(502, { message: 'trivia submission failed' });
		}
	},
	open: async ({ request, locals }) => {
		const form = await request.formData();
		try {
			const { run } = await getTriviaClient(locals.userId).openNextTriviaQuestion({ runId: String(form.get('runId') ?? '') });
			return { run };
		} catch {
			return fail(502, { message: 'could not open the next question' });
		}
	},
	start: async ({ locals }) => {
		try {
			const { run } = await getTriviaClient(locals.userId).startTriviaRun({ language: defaultInputLanguage });
			return { run };
		} catch {
			return fail(502, { message: 'could not start a trivia round' });
		}
	},
	abandon: async ({ request, locals }) => {
		const form = await request.formData();
		try {
			return await getTriviaClient(locals.userId).abandonTriviaRun({ runId: String(form.get('runId') ?? '') });
		} catch { return fail(502, { message: 'could not abandon this run' }); }
	},
	save: async ({ request, locals }) => {
		const form = await request.formData();
		try {
			return await getTriviaClient(locals.userId).saveTriviaWord({ runId: String(form.get('runId') ?? ''), itemId: String(form.get('itemId') ?? '') });
		} catch { return fail(502, { message: 'could not save this word' }); }
	}
};
