import { error } from '@sveltejs/kit';
import { ConnectError, Code } from '@connectrpc/connect';
import { getVocabClient } from '$lib/server/vocabClient';
import { loadActiveCourse } from '$lib/server/course';
import { m } from '$lib/paraglide/messages.js';
import type { PageServerLoad } from './$types';

export const load: PageServerLoad = async ({ locals, params }) => {
	const { language } = await loadActiveCourse(locals.userId);
	const client = getVocabClient(locals.userId);
	try {
		const detail = await client.getWordDetail({
			language,
			userWordId: params.id
		});
		return { detail };
	} catch (err) {
		// GetWordDetail is ownership-scoped, so "not yours" and "no such word"
		// arrive as the same NotFound -- surface both as a 404 rather than a
		// 502, which is what they mean to the person looking at the page.
		if (err instanceof ConnectError && err.code === Code.NotFound) {
			error(404, m.vocabWordNotFound());
		}
		throw err;
	}
};
