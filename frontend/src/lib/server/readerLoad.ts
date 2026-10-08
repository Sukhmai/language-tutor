import { error } from '@sveltejs/kit';
import { getPracticeClient } from '$lib/server/practiceClient';
import { getThreadClient } from '$lib/server/threadClient';
import { loadTextProgress } from '$lib/server/textProgress';
import type { ReaderData } from '$lib/readerData';

/**
 * Everything ThreadReader needs for one of the learner's threads. Shared by
 * `/thread/[id]` and `/` (which renders the latest thread in place), so the
 * two cannot drift. Throws 404 when the thread is missing or not theirs.
 */
export async function loadReader(userId: string, threadId: string): Promise<ReaderData> {
	const thread = await getThreadClient(userId).getThread({ threadId }).catch(() => null);
	if (!thread?.thread) error(404, 'Thread not found');
	if (!thread.thread.textId) error(404, 'Thread has no source material');
	const progress = await loadTextProgress(userId, thread.thread.textId);
	if (!progress) error(404, 'Source material not found');
	const isVideo = progress.text.source === 'youtube' && !!progress.text.analyzedAt;
	const practice = getPracticeClient(userId);
	// Suggestions plus the learner's sets on this video, which mark excerpts
	// done (with their score and arc) or resumable.
	const [excerpts, excerptSets] = isVideo
		? await Promise.all([
				practice.suggestExcerpts({ textId: progress.text.id }).catch(() => null),
				practice.listSets({ textId: progress.text.id }).catch(() => null)
			])
		: [null, null];
	return {
		thread: thread.thread,
		text: progress.text,
		savedSenses: progress.savedSenses,
		excerpts,
		excerptSets
	};
}
