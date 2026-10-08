import { SITE_URL } from '$lib/brand';
import type { RequestHandler } from './$types';

// Only `/` is public: it renders the welcome reader for anyone. Everything
// else is per-user (see robots.txt), so there is nothing else to list.
export const GET: RequestHandler = () =>
	new Response(
		`<?xml version="1.0" encoding="UTF-8"?>\n<urlset xmlns="http://www.sitemaps.org/schemas/sitemap/0.9">\n\t<url><loc>${SITE_URL}/</loc></url>\n</urlset>\n`,
		{ headers: { 'content-type': 'application/xml', 'cache-control': 'public, max-age=3600' } }
	);
