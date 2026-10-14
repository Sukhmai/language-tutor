import { getVocabClient } from '$lib/server/vocabClient';
import { loadStudyLanguage } from '$lib/server/studyLanguage';
import { pageSize, readFilters } from '$lib/vocabFilters';
import type { LayoutServerLoad } from './$types';

// This lives in the layout rather than in +page.server.ts so that the rail
// keeps its words and counts when you navigate from /vocab to /vocab/[id]
// and between words.
export const load: LayoutServerLoad = async ({ locals, url, parent }) => {
	const client = getVocabClient(locals.userId);
	const filters = readFilters(url);
	const language = await loadStudyLanguage(locals.userId, url);

	const [stats, words] = await Promise.all([
		client.getVocabStats({ language }),
		client.listUserWords({
			language,
			pageSize,
			search: filters.search,
			statuses: filters.tiers,
			sort: filters.sort
		})
	]);

	// The root layout already loads the due count for the study panel; reuse it
	// rather than making a second GetDueCount call per navigation.
	const { dueCount, hasAccount } = await parent();

	return {
		dueCount,
		hasAccount,
		stats: stats.stats,
		words: words.words,
		hasNextPage: words.hasNextPage,
		filters
	};
};
