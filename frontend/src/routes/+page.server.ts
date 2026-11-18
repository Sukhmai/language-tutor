import type { PageServerLoad } from './$types';

// The home page is static and public: a visitor with no cookie sees it
// without a guest being created (see classifyCookieless).
export const load: PageServerLoad = ({ setHeaders }) => {
	setHeaders({ vary: 'Cookie' });
	return {};
};
