import { redirect } from '@sveltejs/kit';
import { sanitizeReturnTo, withSignedInFlag } from '$lib/server/authRedirect';
import type { PageServerLoad } from './$types';

export const load: PageServerLoad = async ({ locals, url }) => {
	const returnTo = sanitizeReturnTo(url.searchParams.get('returnTo')) ?? '/';
	// Already signed in: nothing to do here.
	if (locals.hasAccount) redirect(302, returnTo);
	return { returnTo, afterSignIn: withSignedInFlag(returnTo) };
};
