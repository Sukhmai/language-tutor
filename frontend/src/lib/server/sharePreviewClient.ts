import { createClient } from '@connectrpc/connect';
import { createConnectTransport } from '@connectrpc/connect-node';
import { env } from '$env/dynamic/private';
import { SharePreviewService } from '$lib/gen/thread/v1/thread_pb';

/** Public, read-only preview. A visitor needs no session to inspect a link. */
export function getSharePreviewClient() {
	return createClient(SharePreviewService, createConnectTransport({
		baseUrl: env.TEXT_SERVICE_URL ?? 'http://localhost:8080', httpVersion: '1.1'
	}));
}

/** The share id behind a preview text id (`share-<shareId>`), else null. */
export function shareIdOf(textId: string): string | null {
	return textId.startsWith('share-') ? textId.slice('share-'.length) : null;
}
