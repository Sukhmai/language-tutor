import { redirect } from '@sveltejs/kit';
import { getProvider, generateState, generateCodeVerifier } from '$lib/server/oauth';
import type { RequestHandler } from './$types';

export const GET: RequestHandler = async ({ params, cookies }) => {
	const provider = getProvider(params.provider);

	const state = generateState();
	const codeVerifier = generateCodeVerifier();
	const url = provider.createAuthorizationUrl(state, codeVerifier);

	const cookieOpts = {
		path: '/',
		httpOnly: true,
		sameSite: 'lax' as const,
		maxAge: 600 // 10 minutes
	};

	cookies.set('oauth_state', state, cookieOpts);
	cookies.set('oauth_code_verifier', codeVerifier, cookieOpts);

	redirect(302, url.toString());
};
