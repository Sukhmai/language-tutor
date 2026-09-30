import { createClient } from '@connectrpc/connect';
import { createConnectTransport } from '@connectrpc/connect-node';
import { env } from '$env/dynamic/private';
import { UserService } from '$lib/gen/user/v1/user_pb';

const baseUrl = env.TEXT_SERVICE_URL ?? 'http://localhost:8080';

/**
 * Account bootstrap (CreateUser, UpsertOAuthUser). These run before a session
 * exists, so no token is attached; anything acting on the signed-in user
 * lives on another service (e.g. courseClient).
 */
export function getUserClient() {
	const transport = createConnectTransport({ baseUrl, httpVersion: '1.1' });
	return createClient(UserService, transport);
}
