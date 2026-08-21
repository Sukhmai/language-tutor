import { createClient } from '@connectrpc/connect';
import { createConnectTransport } from '@connectrpc/connect-node';
import { env } from '$env/dynamic/private';
import { ComprehensionService } from '$lib/gen/comprehension/v1/comprehension_pb';
import { mintToken } from './jwt';

export function getComprehensionClient(userId: string) {
	const transport = createConnectTransport({
		baseUrl: env.TEXT_SERVICE_URL ?? 'http://localhost:8080',
		httpVersion: '1.1',
		interceptors: [
			(next) => async (req) => {
				const token = await mintToken(userId);
				req.header.set('Authorization', `Bearer ${token}`);
				return next(req);
			}
		]
	});
	return createClient(ComprehensionService, transport);
}
