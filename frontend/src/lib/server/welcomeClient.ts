import { createClient } from '@connectrpc/connect';
import { createConnectTransport } from '@connectrpc/connect-node';
import { env } from '$env/dynamic/private';
import { WelcomeService } from '$lib/gen/welcome/v1/welcome_pb';

const baseUrl = env.TEXT_SERVICE_URL ?? 'http://localhost:8080';

/**
 * The public welcome lesson, for visitors with no user yet. Like the user
 * client it attaches no token: the service is unauthenticated and read-only.
 */
export function getWelcomeClient() {
	const transport = createConnectTransport({ baseUrl, httpVersion: '1.1' });
	return createClient(WelcomeService, transport);
}
