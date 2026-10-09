import Redis from 'ioredis';
import { env } from '$env/dynamic/private';
import type { CookieSerializeOptions } from 'cookie';

export const redis = new Redis(env.REDIS_URL ?? 'redis://localhost:6379');

const SESSION_TTL_SECONDS = 60 * 60 * 24 * 7; // 7 days, sliding
const KEY_PREFIX = 'session:';

export const SESSION_COOKIE: CookieSerializeOptions & { name: string; path: string } = {
	name: 'session',
	path: '/',
	httpOnly: true,
	sameSite: 'lax',
	secure: env.NODE_ENV === 'production',
	maxAge: SESSION_TTL_SECONDS
};

export interface SessionData {
	userId: string;
	hasAccount: boolean; // true once a credential is linked; false for guests
}

function key(sessionId: string): string {
	return `${KEY_PREFIX}${sessionId}`;
}

/** Creates a new session for the given userId and returns the session ID. */
export async function createSession(userId: string, hasAccount: boolean): Promise<string> {
	const sessionId = crypto.randomUUID();
	const data: SessionData = { userId, hasAccount };
	await redis.set(key(sessionId), JSON.stringify(data), 'EX', SESSION_TTL_SECONDS);
	return sessionId;
}

/**
 * Retrieves session data and slides the expiration window.
 * Returns null if the session does not exist or has expired.
 */
export async function getSession(sessionId: string): Promise<SessionData | null> {
	const k = key(sessionId);
	const [[, raw]] = (await redis.multi().get(k).expire(k, SESSION_TTL_SECONDS).exec()) as [
		[null, string | null],
		[null, number]
	];
	return raw ? (JSON.parse(raw) as SessionData) : null;
}

/** Destroys a session (logout). */
export async function destroySession(sessionId: string): Promise<void> {
	await redis.del(key(sessionId));
}

/**
 * Rewrites a live session in place, keeping its id and TTL window. Used when
 * a guest's first credential turns the session into an account session.
 */
export async function updateSession(sessionId: string, patch: Partial<SessionData>): Promise<void> {
	const current = await getSession(sessionId);
	if (!current) return;
	await redis.set(key(sessionId), JSON.stringify({ ...current, ...patch }), 'EX', SESSION_TTL_SECONDS);
}
