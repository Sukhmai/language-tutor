import { error, fail, redirect } from '@sveltejs/kit';
import { getThreadClient } from '$lib/server/threadClient';
import { getPracticeClient } from '$lib/server/practiceClient';
import { loadTextProgress } from '$lib/server/textProgress';
import { saveWord, saveWords, unsaveWord } from '$lib/server/wordActions';
import type { Actions, PageServerLoad } from './$types';

export const load: PageServerLoad = async ({ params, locals, depends }) => {
	// Invalidated by the page once the pipeline's excerpts step completes, so
	// a video opened mid-processing picks up its excerpts without a refresh.
	depends('app:thread-excerpts');
	const thread = await getThreadClient(locals.userId).getThread({ threadId: params.id }).catch(() => null);
	if (!thread?.thread) error(404, 'Thread not found');
	if (!thread.thread.textId) error(404, 'Thread has no source material');
	const progress = await loadTextProgress(locals.userId, thread.thread.textId);
	if (!progress) error(404, 'Source material not found');
	const isVideo = progress.text.source === 'youtube' && !!progress.text.analyzedAt;
	const practice = getPracticeClient(locals.userId);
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
};

export const actions: Actions = {
	saveWord,
	saveWords,
	unsaveWord,
	startVideoPractice: async ({ locals, request, params }) => {
		const form = await request.formData();
		const textId = String(form.get('textId') ?? '');
		const tokenStart = Number(form.get('tokenStart'));
		const tokenEnd = Number(form.get('tokenEnd'));
		if (!textId || !Number.isInteger(tokenStart) || !Number.isInteger(tokenEnd) || tokenEnd <= tokenStart) {
			return fail(400, { practiceError: 'That excerpt is no longer available. Refresh the page and try again.' });
		}
		let setId: string;
		try {
			const thread = await getThreadClient(locals.userId).getThread({ threadId: params.id });
			if (thread.thread?.textId !== textId) return fail(400, { practiceError: 'That excerpt is not from this video.' });
			const result = await getPracticeClient(locals.userId).startSet({ textId, tokenStart, tokenEnd });
			setId = result.setId;
		} catch {
			return fail(400, { practiceError: 'Could not start this set. Refresh the page and try again.' });
		}
		redirect(303, `/practice/video/${setId}`);
	}
};
