import { fail } from '@sveltejs/kit';
import { getVocabClient } from '$lib/server/vocabClient';
import { loadStudyLanguage } from '$lib/server/studyLanguage';
import { m } from '$lib/paraglide/messages.js';
import { WordSort } from '$lib/gen/vocab/v1/vocab_pb';
import { pageSize } from '$lib/vocabFilters';
import type { Actions } from './$types';

function parseSort(value: FormDataEntryValue | null): WordSort {
	const n = Number(value);
	return Number.isFinite(n) && n in WordSort ? (n as WordSort) : WordSort.UNSPECIFIED;
}

// The first page of the rail now comes from the layout's load, driven by the
// URL, so `searchWords` is gone -- filtering is a navigation, not a form post.
// Pagination stays an action: appending a page must not re-run the load and
// discard everything already scrolled past.
export const actions: Actions = {
	loadMoreWords: async ({ request, locals, url }) => {
		const language = await loadStudyLanguage(locals.userId, url);
		const form = await request.formData();
		const search = (form.get('search') ?? '').toString();
		const statuses = form.getAll('status').map((v) => v.toString());
		const sort = parseSort(form.get('sort'));
		const cursorValue = (form.get('cursorValue') ?? '').toString();
		const cursorId = (form.get('cursorId') ?? '').toString();

		const client = getVocabClient(locals.userId);
		try {
			const response = await client.listUserWords({
				language,
				pageSize,
				search,
				statuses,
				sort,
				cursorValue,
				cursorId
			});
			return { words: response.words, hasNextPage: response.hasNextPage };
		} catch {
			return fail(502, { message: m.vocabEmptyState() });
		}
	}
};
