import { error, json } from '@sveltejs/kit';
import { Code, ConnectError } from '@connectrpc/connect';
import { getAskClient } from '$lib/server/askClient';
import type { RequestHandler } from './$types';

// "Ask a tutor" relay. The browser never calls Go directly: AskTakeover POSTs
// here, this endpoint forwards to the AskService with the session credential.
// First turn (no conversationToken) starts a conversation and returns an opaque
// token; later turns pass it back. The tutor's reply arrives on the companion
// SSE route (./ask/stream), not in this response. ?start / ?end are token
// positions identifying the selected phrase (first turn only).
export const POST: RequestHandler = async ({ params, url, request, locals }) => {
	const body = await request.json().catch(() => null);
	if (!body || typeof body.message !== 'string' || body.message.trim() === '') {
		error(400, 'A message is required');
	}
	const message: string = body.message;
	const conversationToken: string | undefined = body.conversationToken;

	try {
		if (!conversationToken) {
			const tokenStart = Number(url.searchParams.get('start'));
			const tokenEnd = Number(url.searchParams.get('end'));
			if (
				!Number.isInteger(tokenStart) ||
				!Number.isInteger(tokenEnd) ||
				tokenStart < 0 ||
				tokenEnd < tokenStart
			) {
				error(400, 'A valid token range is required');
			}
			const res = await getAskClient(locals.userId).startConversation({
				textId: params.id,
				tokenStart,
				tokenEnd,
				message
			});
			return json(
				{ conversationToken: res.conversationToken },
				{ headers: { 'Cache-Control': 'no-store' } }
			);
		}

		await getAskClient(locals.userId).sendMessage({ conversationToken, message });
		return json({ conversationToken }, { headers: { 'Cache-Control': 'no-store' } });
	} catch (err) {
		if (err instanceof ConnectError) {
			if (err.code === Code.FailedPrecondition) error(503, 'The tutor is not available.');
			if (err.code === Code.Unauthenticated) error(401, 'This conversation has expired.');
			if (err.code === Code.PermissionDenied) error(403, 'That is not your conversation.');
			if (err.code === Code.InvalidArgument) error(422, 'That selection cannot be asked about.');
			if (err.code === Code.NotFound) error(404, 'That conversation was not found.');
			if (err.code === Code.Unavailable) error(502, 'The tutor service is busy. Try again.');
		}
		error(502, 'Could not reach the tutor.');
	}
};
