// The set-log rail's sort state lives in the URL so it is shareable and
// survives selecting a set.

export const practiceSetsPageSize = 20;

const SORTS = new Set(['oldest']); // '' (newest) is the default

export type PracticeSort = '' | 'oldest';

export function readPracticeSort(url: URL): PracticeSort {
	const sort = url.searchParams.get('sort') ?? '';
	return SORTS.has(sort) ? (sort as PracticeSort) : '';
}

export function practiceSortToQuery(sort: PracticeSort): string {
	const params = new URLSearchParams();
	if (sort !== '') params.set('sort', sort);
	return params.toString();
}
