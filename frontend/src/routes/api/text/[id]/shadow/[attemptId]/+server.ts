import { error, json } from '@sveltejs/kit';
import { ConnectError } from '@connectrpc/connect';
import { getTextClient } from '$lib/server/textClient';
import type { RequestHandler } from './$types';

// Polled by ShadowFocus after AssessShadowing until prosody_status leaves
// "pending". The [id] segment is not used server-side (the attempt already
// scopes to its text and owner); it keeps the URL under the passage.
export const GET: RequestHandler = async ({ params, locals }) => {
	try {
		const attempt = await getTextClient(locals.userId).getShadowingAttempt({
			attemptId: params.attemptId
		});
		return json(
			{
				prosodyStatus: attempt.prosodyStatus,
				prosody: attempt.prosody
					? {
							paceRatio: attempt.prosody.paceRatio,
							rhythmScore: attempt.prosody.rhythmScore,
							intonationScore: attempt.prosody.intonationScore,
							nativePitch: attempt.prosody.nativePitch,
							learnerPitch: attempt.prosody.learnerPitch
						}
					: null
			},
			{ headers: { 'Cache-Control': 'no-store' } }
		);
	} catch (err) {
		if (err instanceof ConnectError) {
			error(404, 'That attempt was not found.');
		}
		error(502, 'Could not read that attempt.');
	}
};
