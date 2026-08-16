import { fail, redirect } from '@sveltejs/kit';
import { getTextClient } from '$lib/server/textClient';
import { m } from '$lib/paraglide/messages.js';
import {
	defaultInputLanguage,
	defaultTargetLanguage,
	isInputLanguage,
	isTargetLanguage
} from '$lib/languages';
import type { Actions } from './$types';

export const actions: Actions = {
	default: async ({ request, locals }) => {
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
		let id: string;
		try {
			const response = await client.submitText({ content, language, targetLanguage });
			if (!response.text) throw new Error('SubmitText returned no text');
			id = response.text.id;
		} catch {
			return fail(502, { message: m.submitErrorGeneric() });
		}

		throw redirect(303, `/?id=${id}`);
	}
};
