import { getTextClient } from '$lib/server/textClient';
import type { PageServerLoad } from './$types';

export const load: PageServerLoad = async () => {
	const client = getTextClient();
	const response = await client.listTexts({ pageSize: 1 });

	return { text: response.texts[0] ?? null };
};
