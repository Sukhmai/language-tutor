import { json } from '@sveltejs/kit';
import { getComprehensionClient } from '$lib/server/comprehensionClient';
import type { RequestHandler } from './$types';

export const GET: RequestHandler = async ({ params, locals }) => {
	const client = getComprehensionClient(locals.userId);
	try {
		const response = await client.getSession({ threadId: params.id });
		return json({ session: response.session ?? null }, { headers: { 'cache-control': 'no-store' } });
	} catch {
		return json({ session: null }, { headers: { 'cache-control': 'no-store' } });
	}
};

export const POST: RequestHandler = async ({ params, request, locals }) => {
	const body = (await request.json()) as {
		action?: string;
		attemptId?: string;
		answers?: { questionId: string; answer: string }[];
		questionCount?: number;
	};
	const client = getComprehensionClient(locals.userId);

	try {
		switch (body.action) {
			case 'create':
				await client.createSession({ threadId: params.id, questionCount: body.questionCount ?? 5 });
				break;
			case 'retry-generation':
				await client.retryGeneration({ threadId: params.id });
				break;
			case 'save':
				if (!body.attemptId) return json({ error: 'Missing attempt.' }, { status: 400 });
				await client.saveDraftAnswers({ attemptId: body.attemptId, answers: body.answers ?? [] });
				break;
			case 'submit':
				if (!body.attemptId) return json({ error: 'Missing attempt.' }, { status: 400 });
				if (body.answers) await client.saveDraftAnswers({ attemptId: body.attemptId, answers: body.answers });
				await client.submitAttempt({ attemptId: body.attemptId });
				break;
			case 'retry-attempt':
				await client.createRetryAttempt({ threadId: params.id });
				break;
			default:
				return json({ error: 'Unknown action.' }, { status: 400 });
		}
		const response = await client.getSession({ threadId: params.id });
		return json({ session: response.session ?? null });
	} catch {
		return json({ error: 'Could not update comprehension practice.' }, { status: 502 });
	}
};
