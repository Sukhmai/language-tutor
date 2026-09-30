import { goto, invalidateAll } from '$app/navigation';
import { page } from '$app/state';
import { captureAnalytics } from '$lib/analytics';
import { courseKey, sameCourse, type Course } from '$lib/course';

/**
 * Make `to` the active course and re-scope the whole workspace. Shared by
 * the rail lockup (CourseSwitcher) and the mobile bar (CourseSheet).
 * Resolves false when the server refused the switch; the caller keeps the
 * current course in that case.
 */
export async function switchCourse(
	from: Course,
	to: Course,
	source: 'lockup' | 'mobile_bar'
): Promise<boolean> {
	if (sameCourse(from, to)) return true;

	const response = await fetch('/api/course', {
		method: 'PUT',
		headers: { 'content-type': 'application/json' },
		body: JSON.stringify({ language: to.language, targetLanguage: to.targetLanguage })
	}).catch(() => null);
	if (!response?.ok) return false;

	captureAnalytics('course switched', { from: courseKey(from), to: courseKey(to), source });

	// A thread belongs to exactly one course, so the open one can't stay on
	// screen. The index redirects to the new course's latest thread, or to
	// /submit when it has none.
	if (page.url.pathname.startsWith('/thread/')) {
		await goto('/', { invalidateAll: true });
	} else {
		await invalidateAll();
	}
	return true;
}
