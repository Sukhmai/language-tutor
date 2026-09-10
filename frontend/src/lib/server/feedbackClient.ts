import { createClient } from '@connectrpc/connect';
import { createConnectTransport } from '@connectrpc/connect-node';
import { env } from '$env/dynamic/private';
import { FeedbackService } from '$lib/gen/feedback/v1/feedback_pb';
import { mintToken } from './jwt';

const baseUrl = env.TEXT_SERVICE_URL ?? 'http://localhost:8080';

/** Returns a FeedbackService client with the current app user attached. */
export function getFeedbackClient(userId: string) {
	const transport = createConnectTransport({
		baseUrl,
		httpVersion: '1.1',
		interceptors: [
			(next) => async (req) => {
				const token = await mintToken(userId);
				req.header.set('Authorization', `Bearer ${token}`);
				return next(req);
			}
		]
	});
	return createClient(FeedbackService, transport);
}
