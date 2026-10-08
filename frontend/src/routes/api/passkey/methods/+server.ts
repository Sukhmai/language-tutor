import { json } from '@sveltejs/kit';
import { getPasskeyClient } from '$lib/server/passkeyClient';
import { rpcErrorResponse } from '$lib/server/passkeyHttp';
import type { RequestHandler } from './$types';

/** Sign-in methods for the settings list. Guests with no credential get an empty list. */
export const GET: RequestHandler = async ({ locals }) => {
	try {
		const res = await getPasskeyClient(locals.userId).listSignInMethods({});
		return json({
			googleLinked: res.googleLinked,
			passkeys: res.passkeys.map((p) => ({
				id: p.credentialId,
				name: p.name,
				createdAt: p.createdAt,
				lastUsedAt: p.lastUsedAt || null
			}))
		});
	} catch (e) {
		return rpcErrorResponse(e);
	}
};
