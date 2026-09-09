import { env } from '$env/dynamic/private';
import { PostHog } from 'posthog-node';

let client: PostHog | undefined;

function getClient(): PostHog | undefined {
	if (!env.POSTHOG_PROJECT_TOKEN) return undefined;
	client ??= new PostHog(env.POSTHOG_PROJECT_TOKEN, {
		host: env.POSTHOG_HOST || 'https://us.i.posthog.com'
	});
	return client;
}

export function captureServerEvent(
	distinctId: string,
	event: string,
	properties: Record<string, string | number | boolean> = {}
) {
	getClient()?.capture({ distinctId, event, properties: { ...properties, service: 'frontend' } });
}
