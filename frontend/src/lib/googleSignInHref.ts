// Build the /auth/google entry URL with a `returnTo` back to the current
// page, so sign-in lands the user where they started instead of on '/'.
// The server re-validates `returnTo` (see $lib/server/authRedirect.ts); this
// only has to produce a same-origin path and drop our own `signedIn` flag.

export function googleSignInHref(url: URL): string {
	const here = new URL(url);
	here.searchParams.delete('signedIn');
	return `/auth/google?returnTo=${encodeURIComponent(here.pathname + here.search)}`;
}
