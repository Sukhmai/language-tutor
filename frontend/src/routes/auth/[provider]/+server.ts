import { redirect } from '@sveltejs/kit';
import { getProvider, generateState, generateCodeVerifier } from '$lib/server/oauth';
import { sanitizeReturnTo } from '$lib/server/authRedirect';
import type { RequestHandler } from './$types';

export const GET: RequestHandler = async ({ params, url, cookies }) => {
	const provider = getProvider(params.provider);

	const state = generateState();
	const codeVerifier = generateCodeVerifier();
	const authUrl = provider.createAuthorizationUrl(state, codeVerifier);

	const cookieOpts = {
		path: '/',
		httpOnly: true,
		sameSite: 'lax' as const,
		maxAge: 600 // 10 minutes
	};

	cookies.set('oauth_state', state, cookieOpts);
	cookies.set('oauth_code_verifier', codeVerifier, cookieOpts);

	// Carry where to land after sign-in through the round trip. Validated here
	// and again in the callback.
	const returnTo = sanitizeReturnTo(url.searchParams.get('returnTo'));
	if (returnTo) cookies.set('oauth_return_to', returnTo, cookieOpts);
	else cookies.delete('oauth_return_to', { path: '/' });

	redirect(302, authUrl.toString());
};
