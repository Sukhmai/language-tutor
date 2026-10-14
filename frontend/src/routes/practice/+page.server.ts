import { fail } from '@sveltejs/kit';
import { getVocabClient } from '$lib/server/vocabClient';
import { getPracticeClient } from '$lib/server/practiceClient';
import { toVideoRailSet } from '$lib/practice/videoSets';
import { loadStudyLanguage } from '$lib/server/studyLanguage';
import { practiceSetsPageSize } from '$lib/practiceSort';
import type { Actions } from './$types';

export const actions: Actions = {
	// The rail's IntersectionObserver posts here to append the next page of
	// excerpt sets. Offset pagination -- the rail sends how many it already
	// holds.
	loadMoreSets: async ({ request, locals, url }) => {
		const language = await loadStudyLanguage(locals.userId, url);
		const form = await request.formData();
		const offset = Number(form.get('offset') ?? 0);
		const sort = String(form.get('sort') ?? '');
		try {
			const page = await getPracticeClient(locals.userId).listSets({
				language,
				offset: Number.isFinite(offset) && offset > 0 ? offset : 0,
				limit: practiceSetsPageSize,
				sort
			});
			return { videoSets: page.sets.map(toVideoRailSet), videoHasMore: page.hasMore };
		} catch {
			return fail(502, { message: 'load more failed' });
		}
	},

	// The legacy review recap's resume card's "Abandon this set" -- clears the
	// active roster.
	abandon: async ({ locals, url }) => {
		const language = await loadStudyLanguage(locals.userId, url);
		try {
			const client = getVocabClient(locals.userId);
			await client.abandonPracticeSession({ language });
			return { abandoned: true };
		} catch {
			return fail(502, { message: 'could not abandon set' });
		}
	}
};
