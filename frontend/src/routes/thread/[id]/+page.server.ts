import { error, redirect } from '@sveltejs/kit';
import { getThreadClient } from '$lib/server/threadClient';
import { loadTextProgress } from '$lib/server/textProgress';
import { getComprehensionClient } from '$lib/server/comprehensionClient';
import { saveWord, saveWords, unsaveWord } from '$lib/server/wordActions';
import type { Actions, PageServerLoad } from './$types';

export const load: PageServerLoad = async ({ params, locals }) => {
	const thread = await getThreadClient(locals.userId).getThread({ threadId: params.id }).catch(() => null);
	if (!thread?.thread) error(404, 'Thread not found');
	if (thread.thread.kind === 'chat') redirect(302, `/chat/${thread.thread.id}`);
	if (!thread.thread.textId) error(404, 'Thread has no source material');
	const [progress, comprehension] = await Promise.all([
		loadTextProgress(locals.userId, thread.thread.textId),
		getComprehensionClient(locals.userId).getSession({ threadId: params.id }).catch(() => null)
	]);
	if (!progress) error(404, 'Source material not found');
	return { thread: thread.thread, text: progress.text, savedSenses: progress.savedSenses, session: comprehension?.session ?? null };
};

export const actions: Actions = { saveWord, saveWords, unsaveWord };
