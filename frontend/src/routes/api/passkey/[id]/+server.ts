import { json } from '@sveltejs/kit';
import { getPasskeyClient } from '$lib/server/passkeyClient';
import { assertSameOrigin, rpcErrorResponse } from '$lib/server/passkeyHttp';
import type { RequestHandler } from './$types';

export const PATCH: RequestHandler = async (event) => {
	assertSameOrigin(event);
	const body = (await event.request.json().catch(() => null)) as { name?: unknown } | null;
	if (!body || typeof body.name !== 'string') return json({ error: 'InvalidArgument' }, { status: 400 });
	try {
		await getPasskeyClient(event.locals.userId).renamePasskey({
			credentialId: event.params.id,
			name: body.name
		});
		return json({ ok: true });
	} catch (e) {
		return rpcErrorResponse(e);
	}
};

export const DELETE: RequestHandler = async (event) => {
	assertSameOrigin(event);
	try {
		await getPasskeyClient(event.locals.userId).deletePasskey({ credentialId: event.params.id });
		return json({ ok: true });
	} catch (e) {
		return rpcErrorResponse(e);
	}
};
