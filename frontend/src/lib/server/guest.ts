import type { Cookies } from '@sveltejs/kit';
import { welcomeChoice, WELCOME_LANGUAGE_COOKIE, WELCOME_NATIVE_COOKIE } from '$lib/welcomeChoice';
import { createSession, SESSION_COOKIE } from '$lib/server/session';
import { getUserClient } from '$lib/server/userClient';

/**
 * Creates a guest user and a session for this browser, and sets the session
 * cookie. The backend provisions their copy of the welcome lesson in the same
 * call. The lesson and native language come from welcomeChoice -- the same
 * resolution the anonymous welcome reader used, from the languages they
 * picked -- so the lesson they were reading is the one they get.
 */
export async function createGuestSession(cookies: Cookies): Promise<string> {
	const welcome = welcomeChoice(cookies.get(WELCOME_NATIVE_COOKIE), cookies.get(WELCOME_LANGUAGE_COOKIE));
	const { userId } = await getUserClient().createUser({
		preferredCourse: welcome.course,
		nativeLanguage: welcome.native
	});
	const sessionId = await createSession(userId, false);
	cookies.set(SESSION_COOKIE.name, sessionId, SESSION_COOKIE);
	return userId;
}
