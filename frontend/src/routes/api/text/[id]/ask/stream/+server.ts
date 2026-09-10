import { error } from '@sveltejs/kit';
import { env } from '$env/dynamic/private';
import { mintToken } from '$lib/server/jwt';
import type { RequestHandler } from './$types';

const goBaseUrl = env.TEXT_SERVICE_URL ?? 'http://localhost:8080';

// SSE relay for tutor replies. EventSource (which cannot set headers) hits this
// route with the session cookie; we mint the short-lived Go JWT and proxy the
// upstream text/event-stream body straight through. The Omnara org token never
// leaves the Go process, so the stream must originate there.
export const GET: RequestHandler = async ({ url, locals, request }) => {
	const conversation = url.searchParams.get('conversation');
	if (!conversation) error(400, 'conversation is required');
	const after = url.searchParams.get('after') ?? '0';

	const token = await mintToken(locals.userId);
	const target = new URL(`${goBaseUrl}/ask/v1/stream`);
	target.searchParams.set('conversation', conversation);
	target.searchParams.set('after', after);

	let upstream: Response;
	try {
		upstream = await fetch(target, {
			headers: { Authorization: `Bearer ${token}`, Accept: 'text/event-stream' },
			signal: request.signal
		});
	} catch {
		error(502, 'stream unavailable');
	}
	if (!upstream.ok || !upstream.body) {
		error(upstream.status === 401 ? 401 : 502, 'stream unavailable');
	}

	return new Response(upstream.body, {
		headers: {
			'Content-Type': 'text/event-stream',
			'Cache-Control': 'no-cache',
			Connection: 'keep-alive'
		}
	});
};
