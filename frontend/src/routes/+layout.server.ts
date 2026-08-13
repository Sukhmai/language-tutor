import { getTextClient } from '$lib/server/textClient';
import type { LayoutServerLoad } from './$types';

export const load: LayoutServerLoad = async () => {
	const client = getTextClient();
	const list = await client.listTexts({ pageSize: 50 });

	return { texts: list.texts };
};
