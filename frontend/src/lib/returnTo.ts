// Where Exit should go when leaving a full-bleed session route.
//
// Practice, the vocabulary check and the vocabulary browser take over the
// viewport, and their Exit used to be a hardcoded href="/" -- which drops you
// on the default text even if you started from /?id=<something else>. The
// study panel records where you were on the way in.
//
// sessionStorage rather than a ?from= query param: the param would put an
// encoded URL on three otherwise clean, shareable routes and would need the
// same validation anyway. Its one real advantage is surviving a reload or a
// cmd-click into a new tab, and the cost of not having that is falling back
// to '/', which is exactly today's behaviour.

import { browser } from '$app/environment';

const KEY = 'study:return-to';

export function rememberReturnTo(path: string): void {
	if (!browser) return;
	try {
		sessionStorage.setItem(KEY, path);
	} catch {
		// Private-mode / quota failures just mean Exit falls back to '/'.
	}
}

export function readReturnTo(): string {
	if (!browser) return '/';
	let stored: string | null = null;
	try {
		stored = sessionStorage.getItem(KEY);
	} catch {
		return '/';
	}
	// sessionStorage is user-writable, so this is only ever trusted as far as
	// "a path on this origin". '//host' would be a protocol-relative URL off
	// to somewhere else entirely.
	if (stored === null || !stored.startsWith('/') || stored.startsWith('//')) return '/';
	return stored;
}
