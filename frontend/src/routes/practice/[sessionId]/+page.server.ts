import { getVocabClient } from '$lib/server/vocabClient';
import type { PageServerLoad } from './$types';

// The finished set's resolved manifest.
export const load: PageServerLoad = async ({ params, locals }) => {
	const client = getVocabClient(locals.userId);
	const recap = await client.getPracticeSetRecap({ sessionId: params.sessionId });
	return { recap };
};
