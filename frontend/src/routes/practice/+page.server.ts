import { fail } from '@sveltejs/kit';
import { getVocabClient } from '$lib/server/vocabClient';
import { getTriviaClient } from '$lib/server/triviaClient';
import { defaultInputLanguage } from '$lib/languages';
import { practiceSetsPageSize } from '$lib/practiceSort';
import type { Actions } from './$types';

export const actions: Actions = {
	// The rail's IntersectionObserver posts here to append the next page of
	// sets. Offset pagination -- the rail sends how many it already holds.
	loadMoreSets: async ({ request, locals }) => {
		const form = await request.formData();
		const offset = Number(form.get('offset') ?? 0);
		const sort = String(form.get('sort') ?? '');

		try {
			const client = getVocabClient(locals.userId);
			const page = await client.getPracticeSets({
				language: defaultInputLanguage,
				offset: Number.isFinite(offset) && offset > 0 ? offset : 0,
				pageSize: practiceSetsPageSize,
				sort
			});
			return {
				sets: page.sets.map((s) => ({
					sessionId: s.sessionId,
					createdAt: s.createdAt,
					completedAt: s.completedAt,
					totalItems: s.totalItems,
					anchorTitle: s.anchorTitle,
					movesUp: s.movesUp,
					movesDown: s.movesDown,
					accuracy: s.accuracy,
					medianLatencyMs: s.medianLatencyMs,
					items: s.items.map((i) => ({
						section: i.section,
						completed: i.completed,
						outcome: i.outcome
					}))
				})),
				hasNextPage: page.hasNextPage
			};
		} catch {
			return fail(502, { message: 'load more failed' });
		}
	},

	// The resume card's "Abandon this set" -- clears the active roster so the
	// next Begin composes a fresh one.
	abandon: async ({ locals }) => {
		try {
			const client = getVocabClient(locals.userId);
			await client.abandonPracticeSession({ language: defaultInputLanguage });
			return { abandoned: true };
		} catch {
			return fail(502, { message: 'could not abandon set' });
		}
	},
	abandonTrivia: async ({ request, locals }) => {
		const form = await request.formData();
		const runId = String(form.get('runId') ?? '');
		if (!runId) return fail(400, { message: 'run id required' });
		try {
			await getTriviaClient(locals.userId).abandonTriviaRun({ runId });
			return { abandonedTrivia: true };
		} catch {
			return fail(502, { message: 'could not abandon trivia run' });
		}
	}
};
