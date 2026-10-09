import { sequence } from '@sveltejs/kit/hooks';
import type { Handle } from '@sveltejs/kit';
import { paraglideMiddleware } from '$lib/paraglide/server';
import { getSession, SESSION_COOKIE } from '$lib/server/session';
import { createGuestSession } from '$lib/server/guest';
import { classifyCookieless } from '$lib/server/visitor';
import { extractLocaleFromRequest } from '$lib/paraglide/runtime';

const handleAuth: Handle = async ({ event, resolve }) => {
	const sessionId = event.cookies.get(SESSION_COOKIE.name);
	const session = sessionId ? await getSession(sessionId) : null;

	if (session) {
		event.locals.userId = session.userId;
		event.locals.hasAccount = session.hasAccount;
		event.locals.anonymous = false;
		return resolve(event);
	}

	// No session (first visit, or an expired/invalid cookie). A user is only
	// created once the visitor acts: crawlers and previews read the welcome
	// lesson at `/` and leave nothing behind.
	const action = classifyCookieless(event);
	if (action === 'redirect') {
		if (event.url.pathname.startsWith('/api/')) return new Response('Not found', { status: 404 });
		return new Response(null, { status: 302, headers: { location: '/' } });
	}
	if (action === 'anonymous') {
		event.locals.userId = '';
		event.locals.hasAccount = false;
		event.locals.anonymous = true;
		return resolve(event);
	}

	event.locals.userId = await createGuestSession(event.cookies, extractLocaleFromRequest(event.request));
	event.locals.hasAccount = false;
	event.locals.anonymous = false;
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
