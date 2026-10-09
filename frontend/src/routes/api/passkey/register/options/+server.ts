import { json } from '@sveltejs/kit';
import { getPasskeyClient } from '$lib/server/passkeyClient';
import { assertSameOrigin, rateLimit, rpcErrorResponse } from '$lib/server/passkeyHttp';
import type { RequestHandler } from './$types';

/** Starts passkey enrollment for the current user (a guest on first save). */
export const POST: RequestHandler = async (event) => {
	assertSameOrigin(event);
	await rateLimit('passkey-register-begin', event.locals.userId, 20, 60);
	try {
		const res = await getPasskeyClient(event.locals.userId).beginPasskeyRegistration({});
		return json({ options: JSON.parse(res.optionsJson), sessionToken: res.sessionToken });
	} catch (e) {
		return rpcErrorResponse(e);
	}
};
