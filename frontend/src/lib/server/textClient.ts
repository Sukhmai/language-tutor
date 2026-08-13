import { createClient } from '@connectrpc/connect';
import { createConnectTransport } from '@connectrpc/connect-node';
import { env } from '$env/dynamic/private';
import { TextService } from '$lib/gen/text/v1/text_pb';

export function getTextClient() {
	const transport = createConnectTransport({
		baseUrl: env.TEXT_SERVICE_URL ?? 'http://localhost:8080',
		httpVersion: '1.1'
	});
	return createClient(TextService, transport);
}
