import { json, error } from '@sveltejs/kit';
import type { RequestEvent } from '@sveltejs/kit';
import { Code, ConnectError } from '@connectrpc/connect';
import { env as pubEnv } from '$env/dynamic/public';
import { redis } from './session';

/**
 * JSON POST/PATCH/DELETE endpoints sit outside SvelteKit's built-in form CSRF
 * check, so require the browser-set Origin header to be this app.
 */
export function assertSameOrigin({ request, url }: Pick<RequestEvent, 'request' | 'url'>): void {
	const origin = request.headers.get('origin');
	const allowed = new Set([url.origin]);
	if (pubEnv.PUBLIC_APP_URL) allowed.add(new URL(pubEnv.PUBLIC_APP_URL).origin);
	if (!origin || !allowed.has(origin)) error(403, 'Cross-origin request rejected');
}

/** Fixed-window limiter. Fails open if Redis is unreachable (sign-in stays usable). */
export async function rateLimit(bucket: string, id: string, limit: number, windowSeconds: number) {
	const k = `rl:${bucket}:${id}`;
	try {
		const count = await redis.incr(k);
		if (count === 1) await redis.expire(k, windowSeconds);
		if (count > limit) error(429, 'Too many attempts');
	} catch (e) {
		if (e && typeof e === 'object' && 'status' in e) throw e;
	}
}

const statusByCode: Partial<Record<Code, number>> = {
	[Code.InvalidArgument]: 400,
	[Code.Unauthenticated]: 401,
	[Code.PermissionDenied]: 403,
	[Code.NotFound]: 404,
	[Code.AlreadyExists]: 409,
	[Code.FailedPrecondition]: 409,
	[Code.Unavailable]: 503
};

/** Maps an RPC failure to a JSON error without leaking backend messages. */
export function rpcErrorResponse(e: unknown): Response {
	const code = ConnectError.from(e).code;
	return json({ error: Code[code] ?? 'Unknown' }, { status: statusByCode[code] ?? 500 });
}
