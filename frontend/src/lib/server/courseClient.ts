import { createClient } from '@connectrpc/connect';
import { createConnectTransport } from '@connectrpc/connect-node';
import { env } from '$env/dynamic/private';
import { CourseService } from '$lib/gen/course/v1/course_pb';
import { mintToken } from './jwt';

const baseUrl = env.TEXT_SERVICE_URL ?? 'http://localhost:8080';

/** Returns a CourseService client with a signed JWT attached to every request. */
export function getCourseClient(userId: string) {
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
	return createClient(CourseService, transport);
}
