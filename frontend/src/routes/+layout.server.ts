import { getThreadClient } from '$lib/server/threadClient';
import { getVocabClient } from '$lib/server/vocabClient';
import { defaultInputLanguage } from '$lib/languages';
import type { LayoutServerLoad } from './$types';

export const load: LayoutServerLoad = async ({ locals, url, depends }) => {
	depends('app:dueCount');
	depends('app:threads');

	if (url.pathname.startsWith('/login') || url.pathname.startsWith('/auth')) {
		return { threads: [], userId: locals.userId, hasAccount: locals.hasAccount, dueCount: 0 };
	}

	const threadClient = getThreadClient(locals.userId);
	const vocabClient = getVocabClient(locals.userId);
	const [list, due] = await Promise.all([
		threadClient.listThreads({ pageSize: 50 }),
		// This runs on every navigation, so use the aggregate-only RPC rather
		// than constructing review cards whose prompts will be discarded.
		vocabClient.getDueCount({ language: defaultInputLanguage })
	]);

	return { threads: list.threads, userId: locals.userId, hasAccount: locals.hasAccount, dueCount: due.count };
};
