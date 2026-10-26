import { isInputLanguage } from '$lib/languages';
import { getPracticeClient } from './practiceClient';
import { loadStudyLanguage } from './studyLanguage';

/**
 * The language the practice rail and hub show: the `?lang=` filter, else the
 * language of the set the learner practiced last, else the thread-derived
 * study language (a learner with no sets yet).
 */
export async function loadPracticeLanguage(userId: string, url: URL): Promise<string> {
	const requested = url.searchParams.get('lang');
	if (!requested || !isInputLanguage(requested)) {
		try {
			const { sets } = await getPracticeClient(userId).listSets({ limit: 1 });
			const last = sets[0]?.language;
			if (last && isInputLanguage(last)) return last;
		} catch {
			// Fall through to the thread-derived language.
		}
	}
	return loadStudyLanguage(userId, url);
}
