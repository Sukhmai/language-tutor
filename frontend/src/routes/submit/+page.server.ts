import { fail, redirect } from '@sveltejs/kit';
import { getTextClient } from '$lib/server/textClient';
import { saveWord, saveWords, unsaveWord } from '$lib/server/wordActions';
import { m } from '$lib/paraglide/messages.js';
import {
	defaultInputLanguage,
	defaultTargetLanguage,
	isInputLanguage,
	isTargetLanguage
} from '$lib/languages';
import type { Actions } from './$types';
import { captureServerEvent } from '$lib/server/analytics';
import { getUserClient } from '$lib/server/userClient';
import type { PageServerLoad } from './$types';

export const load: PageServerLoad = async ({ locals }) => {
	try {
		const client = getUserClient(locals.userId);
		const [supported, active] = await Promise.all([
			client.listSupportedCourses({}),
			client.getActiveCourse({})
		]);
		return { supportedCourses: supported.courses, activeCourse: active.course };
	} catch {
		// A mixed-version deploy must keep the already-supported course usable.
		return {
			supportedCourses: [{ language: 'es', targetLanguage: 'en' }],
			activeCourse: { language: 'es', targetLanguage: 'en' }
		};
	}
};

export const actions: Actions = {
	submitUrl: async ({ request, locals }) => {
		const form = await request.formData();
		const url = (form.get('url') ?? '').toString().trim();

		if (url === '') {
			return fail(400, { message: m.submitErrorEmpty() });
		}

		const rawLanguage = form.get('language')?.toString();
		const language = isInputLanguage(rawLanguage) ? rawLanguage : defaultInputLanguage;

		const rawTargetLanguage = form.get('targetLanguage')?.toString();
		const targetLanguage = isTargetLanguage(rawTargetLanguage)
			? rawTargetLanguage
			: defaultTargetLanguage;
		let supportedCourses;
		try {
			supportedCourses = (await getUserClient(locals.userId).listSupportedCourses({})).courses;
		} catch {
			supportedCourses = [{ language: defaultInputLanguage, targetLanguage: defaultTargetLanguage }];
		}
		if (!supportedCourses.some((pair) => pair.language === language && pair.targetLanguage === targetLanguage)) {
			return fail(400, { message: m.submitErrorGeneric() });
		}

		const client = getTextClient(locals.userId);
		let threadId: string;
		try {
			const response = await client.submitURL({ url, language, targetLanguage });
			if (!response.text) throw new Error('SubmitURL returned no text');
			threadId = response.threadId;
		} catch {
			captureServerEvent(locals.userId, 'video submission failed', {
				language,
				target_language: targetLanguage,
				stage: 'submission'
			});
			return fail(502, { message: m.submitErrorGeneric() });
		}

		throw redirect(303, `/thread/${threadId}`);
	},

	saveWord,
	saveWords,
	unsaveWord
};
