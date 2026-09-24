import { json } from '@sveltejs/kit';
import type { RequestHandler } from './$types';
import { getUserClient } from '$lib/server/userClient';

// BFF contract for the active directional course. UI placement is kept
// separate; callers never talk directly to the Go service.
export const GET: RequestHandler = async ({ locals }) => {
	const client = getUserClient(locals.userId);
	const [supported, active] = await Promise.all([
		client.listSupportedCourses({}),
		client.getActiveCourse({})
	]);
	return json({ courses: supported.courses, active: active.course });
};

export const PUT: RequestHandler = async ({ locals, request }) => {
	const body: unknown = await request.json().catch(() => null);
	if (
		typeof body !== 'object' ||
		body === null ||
		!('language' in body) ||
		!('targetLanguage' in body) ||
		typeof body.language !== 'string' ||
		typeof body.targetLanguage !== 'string'
	) {
		return json({ error: 'language and targetLanguage are required' }, { status: 400 });
	}
	const { course } = await getUserClient(locals.userId).setActiveCourse({
		language: body.language,
		targetLanguage: body.targetLanguage
	});
	return json({ active: course });
};
