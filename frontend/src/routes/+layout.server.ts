import { getThreadClient } from '$lib/server/threadClient';
import { getVocabClient } from '$lib/server/vocabClient';
import { defaultInputLanguage } from '$lib/languages';
import type { LayoutServerLoad } from './$types';

export const load: LayoutServerLoad = async ({ locals, url, depends }) => {
	depends('app:dueCount');
	depends('app:threads');

	if (url.pathname.startsWith('/login') || url.pathname.startsWith('/auth')) {
		return { threads: [], hasAccount: locals.hasAccount, dueCount: 0 };
	}

	const threadClient = getThreadClient(locals.userId);
	const vocabClient = getVocabClient(locals.userId);
	const [list, due] = await Promise.all([
		threadClient.listThreads({ pageSize: 50 }),
		// Only the count is used (the practice badge), and this runs on
		// every navigation -- skip assembling passages that get discarded.
		vocabClient.listDueWords({ language: defaultInputLanguage, omitContext: true })
	]);

	return { threads: list.threads, hasAccount: locals.hasAccount, dueCount: due.cards.length };
};
