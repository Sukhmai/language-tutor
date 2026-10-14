import { fallbackNativeLanguage, fallbackStudyLanguage } from '$lib/studyLanguage';
import { welcomeChoice, WELCOME_LANGUAGE_COOKIE, WELCOME_NATIVE_COOKIE } from '$lib/welcomeChoice';
import { loadLanguageState } from '$lib/server/studyLanguage';
import { getThreadClient } from '$lib/server/threadClient';
import type { LayoutServerLoad } from './$types';

export const load: LayoutServerLoad = async ({ locals, url, depends, cookies }) => {
	depends('app:threads');
	depends('app:language');

	if (url.pathname.startsWith('/auth')) {
		return {
			threads: [],
			studyLanguage: fallbackStudyLanguage,
			studyLanguages: [fallbackStudyLanguage],
			nativeLanguage: fallbackNativeLanguage,
			userId: locals.userId || null,
			hasAccount: locals.hasAccount,
			dueCount: 0
		};
	}

	if (locals.anonymous) {
		// No user yet, so no threads: the visitor reads the welcome lesson with
		// glosses for the languages they picked. Guest creation makes the same
		// resolution when they first act.
		const welcome = welcomeChoice(cookies.get(WELCOME_NATIVE_COOKIE), cookies.get(WELCOME_LANGUAGE_COOKIE));
		return {
			threads: [],
			studyLanguage: welcome.course.language,
			studyLanguages: [welcome.course.language],
			nativeLanguage: welcome.native,
			welcome: { native: welcome.native, learning: welcome.learning, hover: welcome.hover, needsPick: welcome.needsPick },
			userId: null,
			hasAccount: false,
			dueCount: 0
		};
	}

	const threadClient = getThreadClient(locals.userId);
	const list = await threadClient.listThreads({ pageSize: 50 });
	const { native, studyLanguage, studyLanguages } = await loadLanguageState(
		locals.userId,
		list.threads,
		url.searchParams.get('lang')
	);
	return {
		threads: list.threads,
		studyLanguage,
		studyLanguages,
		nativeLanguage: native,
		userId: locals.userId,
		hasAccount: locals.hasAccount,
		dueCount: 0
	};
};
