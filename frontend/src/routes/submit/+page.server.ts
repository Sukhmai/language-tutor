import { fail, redirect } from '@sveltejs/kit';
import { getTextClient } from '$lib/server/textClient';
import { saveWord, unsaveWord, resetWord } from '$lib/server/wordActions';
import { m } from '$lib/paraglide/messages.js';
import { defaultInputLanguage, isInputLanguage } from '$lib/languages';
import type { Actions } from './$types';
import { captureServerEvent } from '$lib/server/analytics';

export const actions: Actions = {
	submitUrl: async ({ request, locals }) => {
		const form = await request.formData();
		const url = (form.get('url') ?? '').toString().trim();

		if (url === '') {
			return fail(400, { message: m.submitErrorEmpty() });
		}

		const rawLanguage = form.get('language')?.toString();
		const language = isInputLanguage(rawLanguage) ? rawLanguage : defaultInputLanguage;

		const client = getTextClient(locals.userId);
		let threadId: string;
		try {
			const response = await client.submitURL({ url, language });
			if (!response.text) throw new Error('SubmitURL returned no text');
			threadId = response.threadId;
		} catch {
			captureServerEvent(locals.userId, 'video submission failed', {
				language,
				stage: 'submission'
			});
			return fail(502, { message: m.submitErrorGeneric() });
		}

		throw redirect(303, `/thread/${threadId}`);
	},

	saveWord,
	unsaveWord,
	resetWord
};
