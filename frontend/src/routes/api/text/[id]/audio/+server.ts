import { error, json } from '@sveltejs/kit';
import { getTextClient } from '$lib/server/textClient';
import { getWelcomeClient } from '$lib/server/welcomeClient';
import { getSharePreviewClient, shareIdOf } from '$lib/server/sharePreviewClient';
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
		// An anonymous visitor is reading the welcome lesson, whose id is the
		// `id` here; a signed-in learner's id is one of their own text rows.
		// A shared-lesson preview (`share-<shareId>`) is served by the public
		// share service to anyone, signed in or not.
		const shareId = shareIdOf(params.id);
		const playback = shareId
			? (await getSharePreviewClient().getSharePreviewAudioPlayback({ shareId, tokenStart, tokenEnd })).playback!
			: locals.anonymous
				? await getWelcomeClient().getWelcomeAudioPlayback({ lessonId: params.id, tokenStart, tokenEnd })
				: await getTextClient(locals.userId).getAudioPlayback({
						textId: params.id,
						tokenStart,
						tokenEnd
					});
		// Shape the response by hand: waveformPeaks is a Uint8Array, which does
		// not survive JSON.stringify as an array. The selection ribbon's Listen
		// card reads `peaks` / `peakHz`; AudioContextPlayer ignores them.
		return json(
			{
				url: playback.url,
				startMillis: playback.startMillis,
				endMillis: playback.endMillis,
				contentType: playback.contentType,
				expiresAt: playback.expiresAt,
				peaks: Array.from(playback.waveformPeaks),
				peakHz: playback.waveformPeakHz,
				words: playback.words.map((w) => ({
					surface: w.surface,
					startMillis: w.startMillis,
					endMillis: w.endMillis
				}))
			},
			{ headers: { 'Cache-Control': 'no-store' } }
		);
	} catch {
		error(404, 'Audio is not ready for this passage');
	}
};
