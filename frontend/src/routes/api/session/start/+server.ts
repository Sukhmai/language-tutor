import { json } from '@sveltejs/kit';
import { extractLocaleFromRequest } from '$lib/paraglide/runtime';
import { createGuestSession } from '$lib/server/guest';
import { getThreadClient } from '$lib/server/threadClient';
import type { RequestHandler } from './$types';

/**
 * Turns an anonymous visitor into a guest on their first real action (saving
 * a word, asking, starting practice). Their new account already holds a copy
 * of the welcome lesson they were reading, so the client replays the action
 * against that copy's ids. Idempotent: a visitor who already has a session
 * (a double click, a second tab) gets their existing thread back.
 */
export const POST: RequestHandler = async ({ locals, cookies, request }) => {
	let userId = locals.userId;
	if (locals.anonymous) {
		userId = await createGuestSession(cookies, extractLocaleFromRequest(request));
	}
	const { threads } = await getThreadClient(userId).listThreads({ pageSize: 1 });
	const thread = threads[0];
	return json({ threadId: thread?.id ?? null, textId: thread?.textId ?? null });
};
