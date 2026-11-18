import { getVocabClient } from '$lib/server/vocabClient';
import { getPracticeClient } from '$lib/server/practiceClient';
import { forecastTimezone } from '$lib/server/timezone';
import { loadPracticeLanguage } from '$lib/server/practiceLanguage';
import { practiceSetsPageSize, readPracticeSort } from '$lib/practiceSort';
import { isBarePracticePath } from '$lib/practice/videoSets';
import { toLibraryVideo, type LibraryVideo } from '$lib/practice/library';
import type { LayoutServerLoad } from './$types';

// Shared shell data for /practice and the video recaps under it. Lives in the
// layout, like vocab's, so the rail and panel keep their state when the centre
// column swaps to a recap.
export const load: LayoutServerLoad = async ({ locals, url, cookies, depends, parent }) => {
	depends('app:dueCount');
	depends('app:practiceSets');

	const timezone = forecastTimezone(cookies.get('timezone'));
	const sort = readPracticeSort(url);
	const { dueCount, hasAccount } = await parent();

	// Bare takeovers (video runner, storm) render without the shell, so skip the shell's fetches for it.
	if (isBarePracticePath(url.pathname)) {
		return {
			dueCount,
			hasAccount,
			timezone,
			sort,
			videoSets: undefined,
			progress: undefined,
			library: Promise.resolve<LibraryVideo[]>([])
		};
	}

	const practice = getPracticeClient(locals.userId);
	const language = await loadPracticeLanguage(locals.userId, url);

	// Streamed: the hub shows skeleton cards and the rail its plain labels
	// until it lands. A failed call reads as an empty library.
	const library = practice
		.listVideos({ language })
		.then((r) => r.videos.map(toLibraryVideo))
		.catch(() => [] as LibraryVideo[]);

	// A failed call only hides the rail's rows.
	const [videoSets, progress] = await Promise.all([
		practice
			.listSets({ language, limit: practiceSetsPageSize, sort })
			.catch(() => undefined),
		getVocabClient(locals.userId).getPracticeProgress({ language, timezone })
	]);

	// Overrides the root layout's thread-derived value so the language chips
	// and the rail follow what was actually loaded.
	return { dueCount, hasAccount, timezone, sort, videoSets, progress, library, studyLanguage: language };
};
