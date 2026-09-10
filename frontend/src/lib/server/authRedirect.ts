// Validation for the post-sign-in `returnTo` path.
//
// The value originates from a query param on /auth/<provider> and is carried
// through OAuth in a short-lived cookie, so it must be treated as untrusted:
// only ever an absolute path on this origin, and never back into the auth
// flow itself.

export function sanitizeReturnTo(raw: string | null | undefined): string | null {
	if (!raw) return null;
	// Must be a same-origin absolute path. '//host' / '/\host' are
	// protocol-relative URLs to somewhere else.
	if (!raw.startsWith('/') || raw.startsWith('//') || raw.startsWith('/\\')) return null;
	if (raw.startsWith('/auth') || raw.startsWith('/login')) return null;
	return raw;
}

/** Append `signedIn=1` so the destination can show a one-off confirmation. */
export function withSignedInFlag(path: string): string {
	return `${path}${path.includes('?') ? '&' : '?'}signedIn=1`;
}
