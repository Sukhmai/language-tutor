import { error } from '@sveltejs/kit';
import { getChatClient } from '$lib/server/chatClient';
import type { PageServerLoad } from './$types';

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
