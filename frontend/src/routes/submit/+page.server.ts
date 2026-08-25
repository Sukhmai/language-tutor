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

export const actions: Actions = {
	submitText: async ({ request, locals }) => {
		const form = await request.formData();
		const content = (form.get('content') ?? '').toString().trim();

		if (content === '') {
			return fail(400, { message: m.submitErrorEmpty() });
		}

		const rawLanguage = form.get('language')?.toString();
		const language = isInputLanguage(rawLanguage) ? rawLanguage : defaultInputLanguage;

		const rawTargetLanguage = form.get('targetLanguage')?.toString();
		const targetLanguage = isTargetLanguage(rawTargetLanguage)
			? rawTargetLanguage
			: defaultTargetLanguage;

		const client = getTextClient(locals.userId);
		let threadId: string;
		try {
			const response = await client.submitText({ content, language, targetLanguage });
			if (!response.text) throw new Error('SubmitText returned no text');
			threadId = response.threadId;
		} catch {
			return fail(502, { message: m.submitErrorGeneric() });
		}

		throw redirect(303, `/thread/${threadId}`);
	},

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

		const client = getTextClient(locals.userId);
		let threadId: string;
		try {
			const response = await client.submitURL({ url, language, targetLanguage });
			if (!response.text) throw new Error('SubmitURL returned no text');
			threadId = response.threadId;
		} catch {
			return fail(502, { message: m.submitErrorGeneric() });
		}

		throw redirect(303, `/thread/${threadId}`);
	},

	saveWord,
	saveWords,
	unsaveWord
};
