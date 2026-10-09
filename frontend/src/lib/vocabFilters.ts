// The rail's filter state lives in the URL, so a filtered rail is shareable
// and survives navigating between words -- the whole point of making a word a
// page. This module is the single place that translates between the query
// string and the RPC's arguments.
//
// A plain $lib module rather than helpers on +layout.server.ts: SvelteKit
// restricts a +layout.server.ts to `load` plus a fixed set of page options,
// and any other export is rejected outright.

import { WordSort } from '$lib/gen/vocab/v1/vocab_pb';

export const pageSize = 40;

// Readable slugs rather than the raw enum's numbers: these end up in a URL a
// person might send someone.
const SORT_BY_SLUG: Record<string, WordSort> = {
	recent: WordSort.UNSPECIFIED,
	weakest: WordSort.MASTERY_ASC,
	strongest: WordSort.MASTERY_DESC,
	updated: WordSort.RECENTLY_UPDATED
};

export const SLUG_BY_SORT: Record<number, string> = Object.fromEntries(
	Object.entries(SORT_BY_SLUG).map(([slug, sort]) => [sort, slug])
);

const VALID_TIERS = new Set(['new', 'learning', 'familiar', 'strong', 'known']);

export function sortForSlug(slug: string | null): WordSort {
	return (slug !== null ? SORT_BY_SLUG[slug] : undefined) ?? WordSort.UNSPECIFIED;
}

export type VocabFilters = {
	search: string;
	tiers: string[];
	sort: WordSort;
};

/** Parses the rail's filter state out of the URL. Unknown tiers and sorts are
 *  dropped rather than passed through -- these are user-editable and reach a
 *  `status = ANY(...)` predicate on the other side. */
export function readFilters(url: URL): VocabFilters {
	return {
		search: url.searchParams.get('q') ?? '',
		tiers: url.searchParams.getAll('tier').filter((t) => VALID_TIERS.has(t)),
		sort: sortForSlug(url.searchParams.get('sort'))
	};
}

/** The query string for a set of filters, without the leading '?'. */
export function filtersToQuery(filters: VocabFilters): string {
	const params = new URLSearchParams();
	if (filters.search !== '') params.set('q', filters.search);
	for (const tier of filters.tiers) params.append('tier', tier);
	if (filters.sort !== WordSort.UNSPECIFIED) params.set('sort', SLUG_BY_SORT[filters.sort]);
	return params.toString();
}
