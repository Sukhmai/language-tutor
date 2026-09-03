import { error, json } from '@sveltejs/kit';
import { Code, ConnectError } from '@connectrpc/connect';
import { getTextClient } from '$lib/server/textClient';
import type { RequestHandler } from './$types';

// The browser never calls Go directly. It POSTs the recorded WAV here and this
// BFF endpoint forwards it, with the session credential, to the pronunciation
// scorer. Body is the raw 16 kHz mono PCM WAV; ?start / ?end are token
// positions identifying the phrase.
export const POST: RequestHandler = async ({ params, url, request, locals }) => {
	const tokenStart = Number(url.searchParams.get('start'));
	const tokenEnd = Number(url.searchParams.get('end'));
	if (!Number.isInteger(tokenStart) || !Number.isInteger(tokenEnd) || tokenStart < 0 || tokenEnd < tokenStart) {
		error(400, 'A valid token range is required');
	}

	const audio = new Uint8Array(await request.arrayBuffer());
	if (audio.byteLength === 0) {
		error(400, 'A recording is required');
	}

	try {
		const result = await getTextClient(locals.userId).assessShadowing({
			textId: params.id,
			tokenStart,
			tokenEnd,
			audio,
			audioContentType: 'audio/wav'
		});
		return json(
			{
				attemptId: result.attemptId,
				pronScore: result.pronScore,
				accuracyScore: result.accuracyScore,
				fluencyScore: result.fluencyScore,
				completenessScore: result.completenessScore,
				words: result.words.map((w) => ({
					surface: w.surface,
					accuracyScore: w.accuracyScore,
					errorType: w.errorType,
					startMillis: w.startMillis,
					durationMillis: w.durationMillis,
					phonemes: w.phonemes.map((p) => ({ phoneme: p.phoneme, accuracyScore: p.accuracyScore }))
				})),
				prosodyStatus: result.prosodyStatus
			},
			{ headers: { 'Cache-Control': 'no-store' } }
		);
	} catch (err) {
		if (err instanceof ConnectError) {
			if (err.code === Code.FailedPrecondition) error(503, 'Pronunciation scoring is not available.');
			if (err.code === Code.InvalidArgument) error(422, 'No speech was detected in that recording.');
			if (err.code === Code.NotFound) error(404, 'That passage was not found.');
		}
		error(502, 'Could not score that recording.');
	}
};
