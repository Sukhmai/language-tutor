import { redirect } from '@sveltejs/kit';
import { destroySession, SESSION_COOKIE } from '$lib/server/session';
import type { RequestHandler } from './$types';

export const POST: RequestHandler = async ({ cookies }) => {
	const sessionId = cookies.get(SESSION_COOKIE.name);
	if (sessionId) {
		await destroySession(sessionId);
		cookies.delete(SESSION_COOKIE.name, { path: '/' });
	}
	// No login page: hooks.server.ts mints a fresh guest on the next request,
	// so land on the app with a one-off "signed out" confirmation.
	redirect(302, '/?signedOut=1');
};
