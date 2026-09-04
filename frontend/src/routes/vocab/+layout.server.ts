import { getVocabClient } from '$lib/server/vocabClient';
import { defaultInputLanguage } from '$lib/languages';
import { pageSize, readFilters } from '$lib/vocabFilters';
import type { LayoutServerLoad } from './$types';

function forecastTimezone(cookieValue: string | undefined): string {
	if (!cookieValue) return 'UTC';

	try {
		new Intl.DateTimeFormat('en', { timeZone: cookieValue });
		return cookieValue;
	} catch {
		return 'UTC';
	}
}

// This lives in the layout rather than in +page.server.ts so that the rail
// keeps its words and counts when you navigate from /vocab to /vocab/[id]
// and between words.
export const load: LayoutServerLoad = async ({ locals, url, parent, depends, cookies }) => {
	depends('app:reviewForecast');
	const client = getVocabClient(locals.userId);
	const filters = readFilters(url);
	const timezone = forecastTimezone(cookies.get('timezone'));

	const [stats, words, forecast] = await Promise.all([
		client.getVocabStats({ language: defaultInputLanguage }),
		client.listUserWords({
			language: defaultInputLanguage,
			pageSize,
			search: filters.search,
			statuses: filters.tiers,
			sort: filters.sort
		}),
		client.getReviewForecast({
			language: defaultInputLanguage,
			timezone,
			days: 90
		})
	]);

	// The root layout already loads the due count for the study panel; reuse it
	// rather than making a second GetDueCount call per navigation.
	const { dueCount, hasAccount } = await parent();

	return {
		dueCount,
		hasAccount,
		stats: stats.stats,
		forecast,
		words: words.words,
		hasNextPage: words.hasNextPage,
		filters
	};
};
