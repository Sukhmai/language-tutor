import { sequence } from '@sveltejs/kit/hooks';
import type { Handle } from '@sveltejs/kit';
import { paraglideMiddleware } from '$lib/paraglide/server';
import { getSession, createSession, SESSION_COOKIE } from '$lib/server/session';
import { getUserClient } from '$lib/server/userClient';

const handleAuth: Handle = async ({ event, resolve }) => {
	const sessionId = event.cookies.get(SESSION_COOKIE.name);
	const session = sessionId ? await getSession(sessionId) : null;

	if (session) {
		event.locals.userId = session.userId;
		event.locals.hasAccount = session.hasAccount;
	} else {
		// First visit (or an expired/invalid cookie): give this browser a real
		// (guest) user immediately so it can use the product before signing up.
		const { userId } = await getUserClient().createUser({});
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

export const handle: Handle = sequence(handleAuth, handleParaglide);
