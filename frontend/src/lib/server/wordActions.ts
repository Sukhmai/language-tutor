import { fail, type RequestEvent } from '@sveltejs/kit';
import { getVocabClient } from '$lib/server/vocabClient';
import { m } from '$lib/paraglide/messages.js';

/** Shared by every route that renders HoverToken, so `?/saveWord` and
 * `?/unsaveWord` resolve no matter which page the word was clicked on. */
export async function saveWord({ request, locals }: RequestEvent) {
	const form = await request.formData();
	const textId = (form.get('textId') ?? '').toString();
	const tokenPosition = Number(form.get('tokenPosition'));

	if (textId === '' || !Number.isInteger(tokenPosition)) {
		return fail(400, { message: m.saveWordErrorGeneric() });
	}

	const client = getVocabClient(locals.userId);
	try {
		await client.saveWord({ textId, tokenPosition });
	} catch {
		return fail(502, { message: m.saveWordErrorGeneric() });
	}

	return { saved: true };
}

export async function unsaveWord({ request, locals }: RequestEvent) {
	const form = await request.formData();
	const textId = (form.get('textId') ?? '').toString();
	const tokenPosition = Number(form.get('tokenPosition'));

	if (textId === '' || !Number.isInteger(tokenPosition)) {
		return fail(400, { message: m.saveWordErrorGeneric() });
	}

	const client = getVocabClient(locals.userId);
	try {
		await client.removeWord({ textId, tokenPosition });
	} catch {
		return fail(502, { message: m.saveWordErrorGeneric() });
	}

	return { saved: false };
}
