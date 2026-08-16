import { json } from '@sveltejs/kit';
import { getChatClient } from '$lib/server/chatClient';
import { defaultInputLanguage, defaultTargetLanguage, isInputLanguage, isTargetLanguage } from '$lib/languages';
import type { RequestHandler } from './$types';

// A plain JSON endpoint rather than a form action: unlike the one-shot
// paste-and-redirect text tab, chat needs several sequential turns
// rendered as a growing, non-reloading transcript, which fights
// use:enhance's response/invalidation lifecycle. A direct fetch from the
// component gives the page full control over transcript state.
export const POST: RequestHandler = async ({ request, locals }) => {
	const body = await request.json().catch(() => null);
	const content = typeof body?.content === 'string' ? body.content.trim() : '';
	if (content === '') {
		return json({ error: 'content is required' }, { status: 400 });
	}

	const threadId = typeof body?.threadId === 'string' ? body.threadId : '';
	const language = isInputLanguage(body?.language) ? body.language : defaultInputLanguage;
	const targetLanguage = isTargetLanguage(body?.targetLanguage)
		? body.targetLanguage
		: defaultTargetLanguage;
	const responseLength = Number.isInteger(body?.responseLength) ? body.responseLength : 0;

	const client = getChatClient(locals.userId);
	try {
		const response = await client.sendMessage({
			threadId,
			language,
			targetLanguage,
			content,
			responseLength
		});
		return json({
			threadId: response.threadId,
			assistantMessage: response.assistantMessage
		});
	} catch {
		return json({ error: 'chat request failed' }, { status: 502 });
	}
};
