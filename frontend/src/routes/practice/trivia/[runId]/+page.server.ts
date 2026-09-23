import { error, fail } from '@sveltejs/kit';
import { ConnectError, Code } from '@connectrpc/connect';
import { getTriviaClient } from '$lib/server/triviaClient';
import { m } from '$lib/paraglide/messages.js';
import type { Actions, PageServerLoad } from './$types';

// The finished run's ledger, mirroring /practice/[sessionId]'s set recap.
export const load: PageServerLoad = async ({ params, locals }) => {
	const client = getTriviaClient(locals.userId);
	try {
		const { run } = await client.getTriviaRun({ runId: params.runId });
		return { recap: run };
	} catch (err) {
		// Not found (no such run, not yours) and not-yet-completed (still
		// active) both arrive as errors that mean "nothing to show here" --
		// FailedPrecondition included, since a still-active run has no recap.
		if (
			err instanceof ConnectError &&
			(err.code === Code.NotFound || err.code === Code.FailedPrecondition)
		) {
			error(404, m.triviaRunNotFound());
		}
		throw err;
	}
};

export const actions: Actions = {
	save: async ({ request, locals }) => {
		const form = await request.formData();
		const runId = (form.get('runId') ?? '').toString();
		const itemId = (form.get('itemId') ?? '').toString();
		if (runId === '' || itemId === '') return fail(400, { message: 'run id and item id are required' });
		try {
			const result = await getTriviaClient(locals.userId).saveTriviaWord({ runId, itemId });
			return { saved: result.saved };
		} catch {
			return fail(502, { message: 'could not save word' });
		}
	}
};
