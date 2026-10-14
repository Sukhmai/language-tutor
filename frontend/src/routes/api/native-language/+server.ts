import { json } from '@sveltejs/kit';
import type { RequestHandler } from './$types';
import { getCourseClient } from '$lib/server/courseClient';
import { isTargetLanguage } from '$lib/languages';

// BFF contract for the learner's native ("I speak") language. Callers never
// talk directly to the Go service.
export const PUT: RequestHandler = async ({ locals, request }) => {
	const body: unknown = await request.json().catch(() => null);
	const nativeLanguage =
		typeof body === 'object' && body !== null && 'nativeLanguage' in body
			? body.nativeLanguage
			: undefined;
	if (!isTargetLanguage(nativeLanguage)) {
		return json({ error: 'nativeLanguage must be a supported language' }, { status: 400 });
	}
	const res = await getCourseClient(locals.userId).setNativeLanguage({ nativeLanguage });
	return json({ nativeLanguage: res.nativeLanguage });
};
