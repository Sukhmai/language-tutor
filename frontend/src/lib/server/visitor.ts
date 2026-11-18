import type { RequestEvent } from '@sveltejs/kit';

/**
 * What to do with a request that carries no (valid) session.
 *
 * - `anonymous`: serve it with no user. The welcome reader at `/` and the
 *   read-only endpoints behind it. Nothing is written; this is what keeps
 *   crawlers, link previews and drive-by hits from creating users.
 * - `guest`: the visitor is acting (a write, or a user-scoped page), so
 *   create their guest user now, as a first visit used to.
 * - `redirect`: a page or endpoint that only means something to an existing
 *   user (e.g. someone's thread); send them to `/` rather than minting a
 *   user just to 404.
 */
export type CookielessAction = 'anonymous' | 'guest' | 'redirect';

const READ = new Set(['GET', 'HEAD']);

// Anonymous read endpoints behind the welcome reader: audio + timing for a
// lesson (the id is the welcome lesson's, not a text row's).
const welcomeMedia = /^\/api\/text\/[^/]+\/(audio|timing)$/;

// Pages that exist only for a user. Navigating to one is itself the first
// action, so it creates the guest.
const userPages = ['/submit', '/practice', '/vocab', '/chat'];

export function classifyCookieless({ request, url }: Pick<RequestEvent, 'request' | 'url'>): CookielessAction {
	const { pathname } = url;
	const read = READ.has(request.method);

	if (read && (pathname === '/' || pathname === '/read' || pathname === '/sitemap.xml' || /^\/share\/[^/]+$/.test(pathname))) return 'anonymous';
	if (read && welcomeMedia.test(pathname)) return 'anonymous';
	if (request.method === 'POST' && pathname === '/api/session/start') return 'anonymous';
	// Sign-in starts and finishes without a user; the callback upgrades or
	// creates one itself (an empty existingUserId means "create").
	if (pathname === '/auth' || pathname.startsWith('/auth/')) return 'anonymous';

	if (!read) return 'guest';
	if (userPages.some((p) => pathname === p || pathname.startsWith(`${p}/`))) return 'guest';
	return 'redirect';
}
