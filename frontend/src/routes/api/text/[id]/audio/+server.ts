import { error, json } from '@sveltejs/kit';
import { getTextClient } from '$lib/server/textClient';
import type { RequestHandler } from './$types';

// The browser never calls Go directly. This BFF endpoint exchanges the
// session-backed server credential for a narrowly scoped, short-lived R2 URL.
export const GET: RequestHandler = async ({ params, url, locals }) => {
	const tokenStart = Number(url.searchParams.get('start'));
	const tokenEnd = Number(url.searchParams.get('end'));
	if (!Number.isInteger(tokenStart) || !Number.isInteger(tokenEnd) || tokenStart < 0 || tokenEnd < tokenStart) {
		error(400, 'A valid audio token range is required');
	}

	try {
		const playback = await getTextClient(locals.userId).getAudioPlayback({
			textId: params.id,
			tokenStart,
			tokenEnd
		});
		return json(playback, { headers: { 'Cache-Control': 'no-store' } });
	} catch {
		error(404, 'Audio is not ready for this passage');
	}
};
