import { createClient } from '@connectrpc/connect';
import { createConnectTransport } from '@connectrpc/connect-node';
import { env } from '$env/dynamic/private';
import { UserService } from '$lib/gen/user/v1/user_pb';
import { mintToken } from './jwt';

const baseUrl = env.TEXT_SERVICE_URL ?? 'http://localhost:8080';

/** UpsertOAuthUser is used before a session exists; pass userId for authenticated course RPCs. */
export function getUserClient(userId?: string) {
	const transport = createConnectTransport({
		baseUrl,
		httpVersion: '1.1',
		interceptors: userId
			? [
					(next) => async (req) => {
						const token = await mintToken(userId);
						req.header.set('Authorization', `Bearer ${token}`);
						return next(req);
					}
				]
			: []
	});
	return createClient(UserService, transport);
}
