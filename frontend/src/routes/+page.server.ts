import { redirect } from '@sveltejs/kit';
import type { PageServerLoad } from './$types';

export const load: PageServerLoad = async ({ parent }) => {
	const { threads } = await parent();
	const latest = threads[0];
	throw redirect(302, latest ? `/thread/${latest.id}` : '/submit');
};
