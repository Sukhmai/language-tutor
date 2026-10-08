import type { Cookies } from '@sveltejs/kit';
import { inferCourseForLocale } from '$lib/course';
import { createSession, SESSION_COOKIE } from '$lib/server/session';
import { getUserClient } from '$lib/server/userClient';

/**
 * Creates a guest user and a session for this browser, and sets the session
 * cookie. The backend provisions their copy of the welcome lesson in the same
 * call. The starting course is guessed from the interface locale, the same
 * resolution the anonymous welcome reader used, so the lesson they were
 * reading is the one they get.
 */
export async function createGuestSession(cookies: Cookies, locale: string): Promise<string> {
	const { userId } = await getUserClient().createUser({
		preferredCourse: inferCourseForLocale(locale)
	});
	const sessionId = await createSession(userId, false);
	cookies.set(SESSION_COOKIE.name, sessionId, SESSION_COOKIE);
	return userId;
}
