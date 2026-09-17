import { env } from '$env/dynamic/private';
import { json } from '@sveltejs/kit';
import type { RequestHandler } from './$types';

type Health = {
	status?: string;
	release?: string;
};

export const GET: RequestHandler = async ({ fetch }) => {
	const release = env.RELEASE_SHA ?? '';
	const apiUrl = `${env.TEXT_SERVICE_URL ?? 'http://localhost:8080'}/healthz`;

	try {
		const response = await fetch(apiUrl, {
			headers: { Accept: 'application/json' },
			signal: AbortSignal.timeout(2500)
		});
		const api = (await response.json()) as Health;
		if (!response.ok || api.status !== 'ok' || api.release !== release) {
			throw new Error('API health or release mismatch');
		}
	} catch {
		return json(
			{ status: 'unavailable', release },
			{ status: 503, headers: { 'Cache-Control': 'no-store' } }
		);
	}

	return json({ status: 'ok', release }, { headers: { 'Cache-Control': 'no-store' } });
};
