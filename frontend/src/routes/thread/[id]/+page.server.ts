import { fail, redirect } from '@sveltejs/kit';
import { getThreadClient } from '$lib/server/threadClient';
import { getPracticeClient } from '$lib/server/practiceClient';
import { loadReader } from '$lib/server/readerLoad';
import { saveWord, unsaveWord, resetWord } from '$lib/server/wordActions';
import type { Actions, PageServerLoad } from './$types';
import { captureServerEvent } from '$lib/server/analytics';

export const load: PageServerLoad = async ({ params, locals, depends }) => {
	// Invalidated by the page once the pipeline's excerpts step completes, so
	// a video opened mid-processing picks up its excerpts without a refresh.
	depends('app:thread-excerpts');
	return loadReader(locals.userId, params.id);
};

export const actions: Actions = {
	saveWord,
	unsaveWord,
	resetWord,
	createShare: async ({ locals, params }) => {
		try {
			const { shareId } = await getThreadClient(locals.userId).createShare({ threadId: params.id });
			return { shareId };
		} catch {
			captureServerEvent(locals.userId, 'thread share failed', { language: 'unknown', source: 'youtube', stage: 'creation' });
			return fail(400, { shareError: 'This lesson is not ready to share yet. Try again after it finishes processing.' });
		}
	},
	revokeShare: async ({ locals, params }) => {
		try {
			await getThreadClient(locals.userId).revokeShare({ threadId: params.id });
			return { shareRevoked: true };
		} catch {
			captureServerEvent(locals.userId, 'thread share failed', { language: 'unknown', source: 'youtube', stage: 'revocation' });
			return fail(502, { shareError: 'Could not turn off this link. Please try again.' });
		}
	},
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
