import { json } from '@sveltejs/kit';
import { captureServerEvent } from '$lib/server/analytics';
import { getFeedbackClient } from '$lib/server/feedbackClient';
import type { RequestHandler } from './$types';

const categories = new Set(['bug', 'idea', 'confusing', 'other']);
const sources = new Set(['desktop_menu', 'mobile_sheet']);

export const POST: RequestHandler = async ({ request, locals }) => {
	let body: Record<string, unknown>;
	try {
		body = (await request.json()) as Record<string, unknown>;
	} catch {
		captureServerEvent(locals.userId, 'feedback submission failed', {
			language: 'unknown',
			category: 'unknown',
			source: 'unknown',
			stage: 'validation'
		});
		return json({ message: 'Invalid request.' }, { status: 400 });
	}

	const category = typeof body.category === 'string' && categories.has(body.category) ? body.category : '';
	const message = typeof body.message === 'string' ? body.message.trim() : '';
	const route = typeof body.route === 'string' ? body.route : '';
	const language = typeof body.language === 'string' ? body.language : '';
	const source = typeof body.source === 'string' && sources.has(body.source) ? body.source : '';

	if (!category || !message || message.length > 4000 || !language || !source) {
		captureServerEvent(locals.userId, 'feedback submission failed', {
			language: language || 'unknown',
			category: category || 'unknown',
			source: source || 'unknown',
			stage: 'validation'
		});
		return json({ message: 'Invalid feedback.' }, { status: 400 });
	}

	try {
		const result = await getFeedbackClient(locals.userId).submitFeedback({
			category,
			message,
			route,
			language,
			source
		});
		return json({ feedbackId: result.feedbackId }, { headers: { 'Cache-Control': 'no-store' } });
	} catch {
		captureServerEvent(locals.userId, 'feedback submission failed', {
			language,
			category,
			source,
			stage: 'persistence'
		});
		return json({ message: 'Could not save feedback.' }, { status: 502 });
	}
};
