import { error } from '@sveltejs/kit';
import { getPracticeClient } from '$lib/server/practiceClient';
import type { PageServerLoad } from './$types';

// A video set's recap. Rendered in the practice shell (SetRail | recap |
// PracticePanel); the runner itself stays bare.
export const load: PageServerLoad = async ({ params, locals }) => {
	try {
		const recap = await getPracticeClient(locals.userId).getSetRecap({ setId: params.setId });
		return { recap };
	} catch {
		error(404, 'Practice set not found');
	}
};
