import { json } from '@sveltejs/kit';
import { getPasskeyClient } from '$lib/server/passkeyClient';
import { assertSameOrigin, rpcErrorResponse } from '$lib/server/passkeyHttp';
import type { RequestHandler } from './$types';

/** Unlinks Google. The backend refuses to remove the last sign-in method. */
export const DELETE: RequestHandler = async (event) => {
	assertSameOrigin(event);
	try {
		await getPasskeyClient(event.locals.userId).unlinkGoogle({});
		return json({ ok: true });
	} catch (e) {
		return rpcErrorResponse(e);
	}
};
