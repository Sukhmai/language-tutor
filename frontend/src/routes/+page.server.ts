import { getTextClient } from '$lib/server/textClient';
import type { PageServerLoad } from './$types';

export const load: PageServerLoad = async ({ url, parent }) => {
	const { texts } = await parent();

	const selectedId = url.searchParams.get('id');
	let selected = selectedId ? (texts.find((t) => t.id === selectedId) ?? null) : null;
	if (selectedId && !selected) {
		// Selected text fell outside the fetched page -- fetch it directly.
		const client = getTextClient();
		const response = await client.getText({ textId: selectedId });
		selected = response.text ?? null;
	}

	return { text: selected ?? texts[0] ?? null };
};
