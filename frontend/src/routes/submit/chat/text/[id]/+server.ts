import { json, error } from '@sveltejs/kit';
import { loadTextProgress } from '$lib/server/textProgress';
import type { RequestHandler } from './$types';

// Kept as a compatibility route for existing chat clients. New shared text
// progress polling uses /submit/text/:id.
export const GET: RequestHandler = async ({ params, locals }) => {
	const progress = await loadTextProgress(locals.userId, params.id);
	if (!progress) throw error(404, 'text not found');
	return json(progress, { headers: { 'cache-control': 'no-store' } });
};
