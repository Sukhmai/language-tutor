import { getVocabClient } from '$lib/server/vocabClient';
import { getTriviaClient } from '$lib/server/triviaClient';
import { forecastTimezone } from '$lib/server/timezone';
import { defaultInputLanguage } from '$lib/languages';
import { practiceSetsPageSize, readPracticeSort } from '$lib/practiceSort';
import type { LayoutServerLoad } from './$types';

// Shared shell data for /practice and /practice/[sessionId]. Lives in the
// layout, like vocab's, so the rail and panel keep their state when the centre
// column swaps to a set's recap. Composition never happens here -- merely
// visiting the hub must not mint a roster (see PreviewPracticeSession).
export const load: LayoutServerLoad = async ({ locals, url, cookies, depends, parent }) => {
	depends('app:dueCount');
	depends('app:reviewForecast');
	depends('app:practiceSets');

	const timezone = forecastTimezone(cookies.get('timezone'));
	const sort = readPracticeSort(url);
	const { dueCount, hasAccount } = await parent();

	// The card runner (/practice/session) resets to the root layout and never
	// renders this shell -- its `+page@` reset does not stop this server load
	// from running, so skip the hub's data fetches for it explicitly.
	if (url.pathname === '/practice/session' || url.pathname === '/practice/trivia') {
		return {
			dueCount,
			hasAccount,
			timezone,
			sort,
			activeSession: undefined,
			nextSetPreview: undefined,
			forecast: undefined,
			sets: undefined,
			rhythm: undefined,
			tierFlow: undefined,
			passages: undefined,
			progress: undefined,
			activeTrivia: undefined,
			triviaRuns: undefined,
			lastTriviaRun: undefined,
			triviaPersonalBest: 0
		};
	}

	const client = getVocabClient(locals.userId);
	const triviaClient = getTriviaClient(locals.userId);
	const triviaSince = new Date(Date.now() - 30 * 24 * 60 * 60 * 1000).toISOString();

	const [
		activeSession,
		nextSetPreview,
		forecast,
		sets,
		rhythm,
		tierFlow,
		passages,
		progress,
		activeTrivia,
		triviaRuns
	] = await Promise.all([
		client.getActivePracticeSession({ language: defaultInputLanguage }),
		client.previewPracticeSession({ language: defaultInputLanguage }),
		client.getReviewForecast({ language: defaultInputLanguage, timezone, days: 14 }),
		client.getPracticeSets({
			language: defaultInputLanguage,
			offset: 0,
			pageSize: practiceSetsPageSize,
			sort
		}),
		client.getPracticeRhythm({ language: defaultInputLanguage, timezone, days: 28 }),
		client.getPracticeTierFlow({ language: defaultInputLanguage, days: 7 }),
		client.getPracticePassages({ language: defaultInputLanguage }),
		client.getPracticeProgress({ language: defaultInputLanguage, timezone }),
		triviaClient.getActiveTriviaRun({ language: defaultInputLanguage }),
		triviaClient.listTriviaRuns({ language: defaultInputLanguage, since: triviaSince })
	]);

	return {
		dueCount,
		hasAccount,
		timezone,
		sort,
		activeSession,
		nextSetPreview,
		forecast,
		sets,
		rhythm,
		tierFlow,
		passages,
		progress,
		activeTrivia: activeTrivia.run,
		triviaRuns: triviaRuns.runs,
		lastTriviaRun: triviaRuns.runs[0],
		triviaPersonalBest: triviaRuns.personalBest
	};
};
