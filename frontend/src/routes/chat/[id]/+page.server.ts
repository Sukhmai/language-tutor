import { error } from '@sveltejs/kit';
import { getChatClient } from '$lib/server/chatClient';
import { saveWord, saveWords, unsaveWord } from '$lib/server/wordActions';
import type { Actions, PageServerLoad } from './$types';

export const load: PageServerLoad = async ({ params, locals }) => {
	const client = getChatClient(locals.userId);
	const session = await client.getChatSession({ threadId: params.id }).catch(() => null);
	if (!session) {
		error(404, 'Chat not found');
	}

	return {
		threadId: session.id,
		messages: session.messages.map((m) => ({
			role: m.role as 'user' | 'assistant',
			content: m.content,
			textId: m.textId || undefined
		}))
	};
};

// Chat replies also register in the shared study report, so they need the
// same save actions as a source-text thread rather than leaving its chips
// as read-only controls.
export const actions: Actions = { saveWord, saveWords, unsaveWord };
