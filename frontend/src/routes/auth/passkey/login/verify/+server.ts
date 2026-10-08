import { json } from '@sveltejs/kit';
import { getUserClient } from '$lib/server/userClient';
import { captureServerEvent } from '$lib/server/analytics';
import { createSession, destroySession, SESSION_COOKIE } from '$lib/server/session';
import { assertSameOrigin, rateLimit, rpcErrorResponse } from '$lib/server/passkeyHttp';
import type { RequestHandler } from './$types';

/**
 * Finishes passkey sign-in. Only after Go has verified the assertion do we
 * mint a fresh account session, replace the cookie, and drop the previous
 * (guest) session -- the same "sign-in replaces the guest" behavior as Google.
 */
export const POST: RequestHandler = async (event) => {
	assertSameOrigin(event);
	const { request, cookies, getClientAddress } = event;
	await rateLimit('passkey-login-finish', getClientAddress(), 20, 60);

	const body = (await request.json().catch(() => null)) as {
		sessionToken?: unknown;
		assertion?: unknown;
	} | null;
	if (!body || typeof body.sessionToken !== 'string' || typeof body.assertion !== 'object' || !body.assertion) {
		return json({ error: 'InvalidArgument' }, { status: 400 });
	}

	const previous = cookies.get(SESSION_COOKIE.name);
	const failedAs = event.locals.userId || 'anonymous';
	let userId: string;
	try {
		({ userId } = await getUserClient().finishPasskeyLogin({
			sessionToken: body.sessionToken,
			assertionJson: JSON.stringify(body.assertion)
		}));
	} catch (e) {
		captureServerEvent(failedAs, 'user sign in failed', { provider: 'passkey' });
		return rpcErrorResponse(e);
	}

	const sessionId = await createSession(userId, true);
	cookies.set(SESSION_COOKIE.name, sessionId, { ...SESSION_COOKIE, path: '/' });
	if (previous) await destroySession(previous);
	captureServerEvent(userId, 'user signed in', { provider: 'passkey' });
	return json({ ok: true });
};
