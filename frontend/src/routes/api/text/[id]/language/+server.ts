import { error, json } from '@sveltejs/kit';
import { Code, ConnectError } from '@connectrpc/connect';
import { getTextClient } from '$lib/server/textClient';
import { isWelcomeLanguage } from '$lib/welcomeChoice';
import type { RequestHandler } from './$types';

// BFF contract for answering "what language is spoken in this video?" when
// audio detection was below the worker's confidence cutoff. The browser never
// calls Go directly.
export const PUT: RequestHandler = async ({ params, request, locals }) => {
	const body: unknown = await request.json().catch(() => null);
	const language = typeof body === 'object' && body !== null && 'language' in body ? body.language : undefined;
	if (!isWelcomeLanguage(language)) error(400, 'language must be a supported language');
	try {
		await getTextClient(locals.userId).confirmTextLanguage({ textId: params.id, language });
	} catch (err) {
		if (err instanceof ConnectError && err.code === Code.FailedPrecondition) {
			// Already answered (another tab, or a double submit): nothing to do.
			return json({ ok: true }, { headers: { 'cache-control': 'no-store' } });
		}
		throw err;
	}
	return json({ ok: true }, { headers: { 'cache-control': 'no-store' } });
};
