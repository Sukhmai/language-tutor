import { getTextClient } from '$lib/server/textClient';
import type { LayoutServerLoad } from './$types';

export const load: LayoutServerLoad = async ({ locals, url }) => {
	if (url.pathname.startsWith('/login') || url.pathname.startsWith('/auth')) {
		return { texts: [], hasAccount: locals.hasAccount };
	}

	const client = getTextClient(locals.userId);
	const list = await client.listTexts({ pageSize: 50 });

	return { texts: list.texts, hasAccount: locals.hasAccount };
};
