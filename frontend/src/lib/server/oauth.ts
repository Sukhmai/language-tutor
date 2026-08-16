import { Google, generateState, generateCodeVerifier, decodeIdToken } from 'arctic';
import { env } from '$env/dynamic/private';
import { env as pubEnv } from '$env/dynamic/public';
import { error } from '@sveltejs/kit';

export { generateState, generateCodeVerifier };

export interface OAuthProfile {
	sub: string;
	email: string | null;
	name: string;
}

/**
 * Uniform interface for all OAuth providers. Google is the only entry for
 * v1; adding a future provider (e.g. Apple) means adding one more entry to
 * `providers` below — no other file changes needed.
 */
interface OAuthProviderDef {
	/** Builds the provider's authorisation URL. */
	createAuthorizationUrl(state: string, codeVerifier: string): URL;
	/** Exchanges an authorisation code for tokens. */
	validateAuthorizationCode(code: string, codeVerifier: string): Promise<unknown>;
	/** Extracts a normalised profile from the provider's token response. */
	getProfile(tokens: unknown): Promise<OAuthProfile>;
}

/** Throws at startup if a required env var is missing. */
function required(name: string, value: string | undefined): string {
	if (!value) throw new Error(`Missing required environment variable: ${name}`);
	return value;
}

function callbackUrl(provider: string): string {
	const base = pubEnv.PUBLIC_APP_URL ?? 'http://localhost:5173';
	return `${base}/auth/${provider}/callback`;
}

function makeGoogle() {
	return new Google(
		required('GOOGLE_CLIENT_ID', env.GOOGLE_CLIENT_ID),
		required('GOOGLE_CLIENT_SECRET', env.GOOGLE_CLIENT_SECRET),
		callbackUrl('google')
	);
}

const providers: Record<string, OAuthProviderDef> = {
	google: {
		createAuthorizationUrl: (state, codeVerifier) =>
			makeGoogle().createAuthorizationURL(state, codeVerifier, ['openid', 'email', 'profile']),
		validateAuthorizationCode: (code, codeVerifier) =>
			makeGoogle().validateAuthorizationCode(code, codeVerifier),
		async getProfile(tokens) {
			const t = tokens as { idToken(): string };
			const claims = decodeIdToken(t.idToken()) as Record<string, unknown>;
			return {
				sub: claims['sub'] as string,
				email: (claims['email'] as string) ?? null,
				name: (claims['name'] as string) ?? ''
			};
		}
	}
};

/** Returns the provider definition or throws a 404. */
export function getProvider(name: string): OAuthProviderDef {
	const provider = providers[name];
	if (!provider) error(404, `Unknown OAuth provider: ${name}`);
	return provider;
}
