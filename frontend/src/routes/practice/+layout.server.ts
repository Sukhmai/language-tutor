import { getVocabClient } from '$lib/server/vocabClient';
import { getPracticeClient } from '$lib/server/practiceClient';
import { forecastTimezone } from '$lib/server/timezone';
import { loadStudyLanguage } from '$lib/server/studyLanguage';
import { practiceSetsPageSize, readPracticeSort } from '$lib/practiceSort';
import { isVideoRunnerPath } from '$lib/practice/videoSets';
import { toLibraryVideo, type LibraryVideo } from '$lib/practice/library';
import type { LayoutServerLoad } from './$types';

// Shared shell data for /practice and the recaps under it. Lives in the
// layout, like vocab's, so the rail and panel keep their state when the centre
// column swaps to a recap.
export const load: LayoutServerLoad = async ({ locals, url, cookies, depends, parent }) => {
	depends('app:dueCount');
	depends('app:practiceSets');

	const timezone = forecastTimezone(cookies.get('timezone'));
	const sort = readPracticeSort(url);
	const { dueCount, hasAccount } = await parent();

	// The runners render bare (the video runner here, the legacy card runner
	// via its `+page@` reset, which does not stop this load from running), so
	// skip the shell's fetches for them.
	if (isVideoRunnerPath(url.pathname) || url.pathname === '/practice/session') {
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
	const language = await loadStudyLanguage(locals.userId, url);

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

	return { dueCount, hasAccount, timezone, sort, videoSets, progress, library };
};
