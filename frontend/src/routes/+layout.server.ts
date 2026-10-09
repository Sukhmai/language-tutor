import { fallbackCourseState, inferCourseForLocale } from '$lib/course';
import { getLocale } from '$lib/paraglide/runtime';
import { loadCourseState } from '$lib/server/course';
import { getThreadClient } from '$lib/server/threadClient';
import type { LayoutServerLoad } from './$types';

export const load: LayoutServerLoad = async ({ locals, url, depends }) => {
	depends('app:threads');
	depends('app:course');

	if (url.pathname.startsWith('/auth')) {
		return {
			threads: [],
			course: fallbackCourseState,
			userId: locals.userId || null,
			hasAccount: locals.hasAccount,
			dueCount: 0
		};
	}

	if (locals.anonymous) {
		// No user yet, so no threads and no server-side course: the visitor
		// reads the welcome lesson for the course their locale suggests, the
		// same guess guest creation will make when they first act.
		const active = inferCourseForLocale(getLocale());
		return {
			threads: [],
			course: { courses: [active], active },
			userId: null,
			hasAccount: false,
			dueCount: 0
		};
	}

	const threadClient = getThreadClient(locals.userId);
	// The thread list is scoped server-side to the active course, so both
	// load in parallel.
	const [list, course] = await Promise.all([
		threadClient.listThreads({ pageSize: 50 }),
		loadCourseState(locals.userId)
	]);
	return {
		threads: list.threads,
		course,
		userId: locals.userId,
		hasAccount: locals.hasAccount,
		dueCount: 0
	};
};
