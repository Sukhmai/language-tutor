import { redirect } from '@sveltejs/kit';
import { inferCourseForLocale } from '$lib/course';
import { getLocale } from '$lib/paraglide/runtime';
import { loadReader } from '$lib/server/readerLoad';
import { loadWelcomeReader } from '$lib/server/welcomeReader';
import { saveWord, unsaveWord, resetWord } from '$lib/server/wordActions';
import type { Actions, PageServerLoad } from './$types';

// `/` is the reader itself, not a redirect to it: a first visit renders the
// welcome lesson (no user is created until the visitor acts), and a returning
// learner sees their latest thread in place. That also means a crawler gets a
// real page here.
export const load: PageServerLoad = async ({ locals, parent, depends, setHeaders }) => {
	depends('app:thread-excerpts');
	// The lesson follows the visitor's locale (cookie, then Accept-Language),
	// and a signed-in learner sees something else entirely.
	setHeaders({ vary: 'Accept-Language, Cookie' });

	if (locals.anonymous) {
		return { anonymous: true, reader: await loadWelcomeReader(inferCourseForLocale(getLocale())) };
	}

	const { threads } = await parent();
	const latest = threads[0];
	if (!latest) redirect(302, '/submit');
	return { anonymous: false, reader: await loadReader(locals.userId, latest.id) };
};

// The reader's word actions post to the page they're on, which is now `/` as
// well as `/thread/[id]`. (startVideoPractice posts to its thread explicitly.)
export const actions: Actions = { saveWord, unsaveWord, resetWord };
