import { SignJWT } from 'jose';
import { env } from '$env/dynamic/private';

const secret = new TextEncoder().encode(env.JWT_SECRET);

/**
 * Mints a short-lived HS256 JWT for the given userId.
 * Passed as a Bearer token on outgoing Go RPC calls.
 */
export async function mintToken(userId: string): Promise<string> {
	// An anonymous visitor has no user (see App.Locals). Never mint a token
	// for nobody: reaching a user-scoped RPC from such a request is a bug.
	if (!userId) throw new Error('mintToken: no user for this request');
	return new SignJWT()
		.setProtectedHeader({ alg: 'HS256' })
		.setSubject(userId)
		.setIssuedAt()
		.setExpirationTime('15m')
		.sign(secret);
}
