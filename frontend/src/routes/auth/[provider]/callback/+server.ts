import { redirect, error } from '@sveltejs/kit';
import { getUserClient } from '$lib/server/userClient';
import { createSession, SESSION_COOKIE } from '$lib/server/session';
import { getProvider } from '$lib/server/oauth';
import { sanitizeReturnTo, withSignedInFlag } from '$lib/server/authRedirect';
import type { RequestHandler } from './$types';

export const GET: RequestHandler = async ({ params, url, cookies, locals }) => {
	const provider = getProvider(params.provider);

	// CSRF check
	const storedState = cookies.get('oauth_state');
	const returnedState = url.searchParams.get('state');
	if (!storedState || storedState !== returnedState) {
		error(400, 'OAuth state mismatch');
	}

	const code = url.searchParams.get('code');
	if (!code) error(400, 'Missing authorization code');

	const codeVerifier = cookies.get('oauth_code_verifier');
	if (!codeVerifier) error(400, 'Missing code verifier');

	// Exchange code for tokens and extract profile
	const tokens = await provider.validateAuthorizationCode(code, codeVerifier);
	const profile = await provider.getProfile(tokens);

	const client = getUserClient();
	const { userId } = await client.upsertOAuthUser({
		provider: params.provider,
		subject: profile.sub,
		profileJson: JSON.stringify(profile),
		existingUserId: locals.userId
	});

	const sessionId = await createSession(userId, true);

	const returnTo = sanitizeReturnTo(cookies.get('oauth_return_to')) ?? '/';

	cookies.delete('oauth_state', { path: '/' });
	cookies.delete('oauth_code_verifier', { path: '/' });
	cookies.delete('oauth_return_to', { path: '/' });
	cookies.set(SESSION_COOKIE.name, sessionId, { ...SESSION_COOKIE, path: '/' });

	redirect(302, withSignedInFlag(returnTo));
};
