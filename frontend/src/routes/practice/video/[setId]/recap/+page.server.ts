import { error } from '@sveltejs/kit';
import { getPracticeClient } from '$lib/server/practiceClient';
import { loadTextContext } from '$lib/server/textProgress';
import type { PageServerLoad } from './$types';

// A video set's recap. Rendered in the practice shell (SetRail | recap |
// PracticePanel); the runner itself stays bare.
export const load: PageServerLoad = async ({ params, locals }) => {
	try {
		const recap = await getPracticeClient(locals.userId).getSetRecap({ setId: params.setId });
		const { textId, tokenStart, tokenEnd } = recap.summary!;
		// The excerpt's tokens, loaded once: the passage and every line quoted in
		// the rows select their range from it (TargetText).
		const textContext = await loadTextContext(locals.userId, textId, { tokenStart, tokenEnd });
		return { recap, textContext };
	} catch {
		error(404, 'Practice set not found');
	}
};
