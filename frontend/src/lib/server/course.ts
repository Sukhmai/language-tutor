import { fallbackCourseState, type Course, type CourseState } from '$lib/course';
import { getCourseClient } from './courseClient';

function plain(course: Course | undefined): Course | undefined {
	return course ? { language: course.language, targetLanguage: course.targetLanguage } : undefined;
}

/** Supported courses + the learner's active one, as plain serializable objects. */
export async function loadCourseState(userId: string): Promise<CourseState> {
	try {
		const client = getCourseClient(userId);
		const [supported, active] = await Promise.all([
			client.listSupportedCourses({}),
			client.getActiveCourse({})
		]);
		const courses = supported.courses.map((c) => plain(c)!);
		return { courses, active: plain(active.course) ?? fallbackCourseState.active };
	} catch {
		return fallbackCourseState;
	}
}

/**
 * Just the active course, for loads/actions/endpoints that scope an RPC to
 * it. Cheaper than waiting on the root layout via parent(), and usable in
 * actions and +server routes where parent() doesn't exist.
 */
export async function loadActiveCourse(userId: string): Promise<Course> {
	try {
		const { course } = await getCourseClient(userId).getActiveCourse({});
		return plain(course) ?? fallbackCourseState.active;
	} catch {
		return fallbackCourseState.active;
	}
}
