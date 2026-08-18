import { fail } from '@sveltejs/kit';
import { getVocabClient } from '$lib/server/vocabClient';
import { defaultInputLanguage } from '$lib/languages';
import { m } from '$lib/paraglide/messages.js';
import { WordSort } from '$lib/gen/vocab/v1/vocab_pb';
import type { Actions, PageServerLoad } from './$types';

const pageSize = 40;

export const load: PageServerLoad = async ({ locals }) => {
	const client = getVocabClient(locals.userId);
	const [stats, words] = await Promise.all([
		client.getVocabStats({ language: defaultInputLanguage }),
		client.listUserWords({ language: defaultInputLanguage, pageSize })
	]);
	return {
		stats: stats.stats,
		words: words.words,
		hasNextPage: words.hasNextPage
	};
};

function parseSort(value: FormDataEntryValue | null): WordSort {
	const n = Number(value);
	return Number.isFinite(n) && n in WordSort ? (n as WordSort) : WordSort.UNSPECIFIED;
}

export const actions: Actions = {
	// Re-runs the word list from scratch with the current search/status
	// filter/sort state -- resets pagination, since a new filter set makes
	// any prior cursor meaningless.
	searchWords: async ({ request, locals }) => {
		const form = await request.formData();
		const search = (form.get('search') ?? '').toString();
		const statuses = form.getAll('status').map((v) => v.toString());
		const sort = parseSort(form.get('sort'));

		const client = getVocabClient(locals.userId);
		try {
			const response = await client.listUserWords({
				language: defaultInputLanguage,
				pageSize,
				search,
				statuses,
				sort
			});
			return { words: response.words, hasNextPage: response.hasNextPage };
		} catch {
			return fail(502, { message: m.vocabEmptyState() });
		}
	},

	// Fetches the next page for the same filters, using the last row's
	// sort-column value as the keyset cursor (see ListUserWordsRequest's
	// cursor_value/cursor_id -- meaning depends on which sort is active).
	loadMoreWords: async ({ request, locals }) => {
		const form = await request.formData();
		const search = (form.get('search') ?? '').toString();
		const statuses = form.getAll('status').map((v) => v.toString());
		const sort = parseSort(form.get('sort'));
		const cursorValue = (form.get('cursorValue') ?? '').toString();
		const cursorId = (form.get('cursorId') ?? '').toString();

		const client = getVocabClient(locals.userId);
		try {
			const response = await client.listUserWords({
				language: defaultInputLanguage,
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
