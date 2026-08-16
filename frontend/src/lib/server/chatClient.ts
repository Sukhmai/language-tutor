import { createClient } from '@connectrpc/connect';
import { createConnectTransport } from '@connectrpc/connect-node';
import { env } from '$env/dynamic/private';
import { ChatService } from '$lib/gen/chat/v1/chat_pb';
import { mintToken } from './jwt';

const baseUrl = env.TEXT_SERVICE_URL ?? 'http://localhost:8080';

/** Returns a ChatService client with a signed JWT attached to every request. */
export function getChatClient(userId: string) {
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
	return createClient(ChatService, transport);
}
