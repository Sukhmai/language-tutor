import { error, json } from '@sveltejs/kit';
import { getTextClient } from '$lib/server/textClient';
import { getWelcomeClient } from '$lib/server/welcomeClient';
import { getSharePreviewClient, shareIdOf } from '$lib/server/sharePreviewClient';
import type { RequestHandler } from './$types';

// Whole-text per-token audio alignment, in absolute source-track
// milliseconds -- for syncing the transcript against a video the client
// plays through its own surface (the YouTube embed), not for audio
// playback. Distinct from the /audio route: no token range, no presigned
// URL, no waveform.
export const GET: RequestHandler = async ({ params, locals }) => {
	try {
		const shareId = shareIdOf(params.id);
		const timing = shareId
			? await getSharePreviewClient().getSharePreviewTiming({ shareId })
			: locals.anonymous
				? await getWelcomeClient().getWelcomeTiming({ lessonId: params.id })
				: await getTextClient(locals.userId).getTranscriptTiming({ textId: params.id });
		return json(
			{
				timings: timing.timings.map((t) => ({
					position: t.position,
					startMillis: t.startMillis,
					endMillis: t.endMillis
				}))
			},
			{ headers: { 'Cache-Control': 'no-store' } }
		);
	} catch {
		error(404, 'Timing is not available for this text');
	}
};
