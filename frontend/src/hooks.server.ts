import { sequence } from '@sveltejs/kit/hooks';
import type { Handle } from '@sveltejs/kit';
import { paraglideMiddleware } from '$lib/paraglide/server';
import { getSession, createSession, SESSION_COOKIE } from '$lib/server/session';
import { getUserClient } from '$lib/server/userClient';
import { extractLocaleFromRequest } from '$lib/paraglide/runtime';
import { inferCourseForLocale } from '$lib/course';

const handleAuth: Handle = async ({ event, resolve }) => {
	const sessionId = event.cookies.get(SESSION_COOKIE.name);
	const session = sessionId ? await getSession(sessionId) : null;

	if (session) {
		event.locals.userId = session.userId;
		event.locals.hasAccount = session.hasAccount;
	} else {
		// First visit (or an expired/invalid cookie): give this browser a real
		// (guest) user immediately so it can use the product before signing up.
		// Its starting course is guessed from the same locale resolution the
		// interface uses (cookie, then Accept-Language), so the two agree on
		// first visit.
		const locale = extractLocaleFromRequest(event.request);
		const { userId } = await getUserClient().createUser({
			preferredCourse: inferCourseForLocale(locale)
		});
		const newSessionId = await createSession(userId, false);
		event.cookies.set(SESSION_COOKIE.name, newSessionId, SESSION_COOKIE);
		event.locals.userId = userId;
		event.locals.hasAccount = false;
	}

	return resolve(event);
};

const handleParaglide: Handle = ({ event, resolve }) =>
	paraglideMiddleware(event.request, ({ request: localizedRequest, locale }) => {
		event.request = localizedRequest;

		return resolve(event, {
			transformPageChunk: ({ html }) => html.replace('%paraglide.lang%', locale)
		});
	});

const handleApplication = sequence(handleAuth, handleParaglide);

export const handle: Handle = ({ event, resolve }) => {
	// Deployment/readiness probes must not create guest users, Redis sessions,
	// analytics events, or locale redirects.
	if (event.url.pathname === '/healthz') {
		return resolve(event);
	}
	return handleApplication({ event, resolve });
};
