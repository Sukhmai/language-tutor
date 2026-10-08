import { json } from '@sveltejs/kit';
import { getUserClient } from '$lib/server/userClient';
import { assertSameOrigin, rateLimit, rpcErrorResponse } from '$lib/server/passkeyHttp';
import type { RequestHandler } from './$types';

/** Starts a discoverable passkey sign-in. Public: no session required. */
export const POST: RequestHandler = async (event) => {
	assertSameOrigin(event);
	await rateLimit('passkey-login-begin', event.getClientAddress(), 30, 60);
	try {
		const res = await getUserClient().beginPasskeyLogin({});
		return json({ options: JSON.parse(res.optionsJson), sessionToken: res.sessionToken });
	} catch (e) {
		return rpcErrorResponse(e);
	}
};
