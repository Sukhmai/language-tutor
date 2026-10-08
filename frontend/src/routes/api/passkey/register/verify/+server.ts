import { json } from '@sveltejs/kit';
import { getPasskeyClient } from '$lib/server/passkeyClient';
import { updateSession, SESSION_COOKIE } from '$lib/server/session';
import { assertSameOrigin, rateLimit, rpcErrorResponse } from '$lib/server/passkeyHttp';
import type { RequestHandler } from './$types';

/**
 * Finishes enrollment. When this was the account's first credential, the
 * guest session is upgraded in place (same user id; no data moves).
 */
export const POST: RequestHandler = async (event) => {
	assertSameOrigin(event);
	const { request, cookies, locals } = event;
	await rateLimit('passkey-register-finish', locals.userId, 20, 60);

	const body = (await request.json().catch(() => null)) as {
		sessionToken?: unknown;
		attestation?: unknown;
	} | null;
	if (!body || typeof body.sessionToken !== 'string' || typeof body.attestation !== 'object' || !body.attestation) {
		return json({ error: 'InvalidArgument' }, { status: 400 });
	}

	try {
		const res = await getPasskeyClient(locals.userId).finishPasskeyRegistration({
			sessionToken: body.sessionToken,
			attestationJson: JSON.stringify(body.attestation)
		});
		if (res.becameAccount) {
			const sessionId = cookies.get(SESSION_COOKIE.name);
			if (sessionId) await updateSession(sessionId, { hasAccount: true });
		}
		return json({ credentialId: res.credentialId, becameAccount: res.becameAccount });
	} catch (e) {
		return rpcErrorResponse(e);
	}
};
