import { error, json } from '@sveltejs/kit';
import { Code, ConnectError } from '@connectrpc/connect';
import { getTextClient } from '$lib/server/textClient';
import type { RequestHandler } from './$types';

// The learner's own recording for one attempt. GET exchanges the session
// credential for a short-lived presigned R2 URL (the feedback panel's "Play
// yours"); DELETE removes the object when the panel closes. The [id] segment is
// not used server-side — the attempt already scopes to its text and owner.

export const GET: RequestHandler = async ({ params, locals }) => {
	try {
		const playback = await getTextClient(locals.userId).getShadowingPlayback({
			attemptId: params.attemptId
		});
		return json(
			{
				url: playback.url,
				contentType: playback.contentType,
				expiresAt: playback.expiresAt
			},
			{ headers: { 'Cache-Control': 'no-store' } }
		);
	} catch (err) {
		if (err instanceof ConnectError && err.code === Code.FailedPrecondition) {
			error(410, 'That recording is no longer available.');
		}
		if (err instanceof ConnectError && err.code === Code.NotFound) {
			error(404, 'That attempt was not found.');
		}
		error(502, 'Could not load that recording.');
	}
};

export const DELETE: RequestHandler = async ({ params, locals }) => {
	try {
		await getTextClient(locals.userId).deleteShadowingRecording({ attemptId: params.attemptId });
		return new Response(null, { status: 204 });
	} catch (err) {
		if (err instanceof ConnectError && err.code === Code.NotFound) {
			error(404, 'That attempt was not found.');
		}
		error(502, 'Could not delete that recording.');
	}
};
