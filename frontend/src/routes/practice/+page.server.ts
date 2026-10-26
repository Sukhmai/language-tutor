import { fail } from '@sveltejs/kit';
import { getPracticeClient } from '$lib/server/practiceClient';
import { toVideoRailSet } from '$lib/practice/videoSets';
import { loadStudyLanguage } from '$lib/server/studyLanguage';
import { practiceSetsPageSize } from '$lib/practiceSort';
import type { Actions } from './$types';

export const actions: Actions = {
	// The rail's IntersectionObserver posts here to append the next page of
	// excerpt sets. Offset pagination -- the rail sends how many it already
	// holds.
	loadMoreSets: async ({ request, locals }) => {
		const form = await request.formData();
		// The action URL carries no `?lang=`, so the rail forwards its filter in
		// the body; loadStudyLanguage validates it.
		const lang = new URL('/practice', 'http://internal');
		const requested = String(form.get('lang') ?? '');
		if (requested) lang.searchParams.set('lang', requested);
		const language = await loadStudyLanguage(locals.userId, lang);
		const offset = Number(form.get('offset') ?? 0);
		const sort = String(form.get('sort') ?? '');
		try {
			const page = await getPracticeClient(locals.userId).listSets({
				language,
				offset: Number.isFinite(offset) && offset > 0 ? offset : 0,
				limit: practiceSetsPageSize,
				sort
			});
			return { videoSets: page.sets.map(toVideoRailSet), videoHasMore: page.hasMore };
		} catch {
			return fail(502, { message: 'load more failed' });
		}
	}
};
