import { createClient } from '@connectrpc/connect';
import { createConnectTransport } from '@connectrpc/connect-node';
import { env } from '$env/dynamic/private';
import { ThreadService } from '$lib/gen/thread/v1/thread_pb';
import { mintToken } from './jwt';

const baseUrl = env.TEXT_SERVICE_URL ?? 'http://localhost:8080';

/** Returns a ThreadService client with a signed JWT attached to every request. */
export function getThreadClient(userId: string) {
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
	return createClient(ThreadService, transport);
}
