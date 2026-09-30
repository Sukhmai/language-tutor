import { createClient } from '@connectrpc/connect';
import { createConnectTransport } from '@connectrpc/connect-node';
import { env } from '$env/dynamic/private';
import { PracticeService } from '$lib/gen/practice/v1/practice_pb';
import { mintToken } from './jwt';

export function getPracticeClient(userId: string) {
 const transport = createConnectTransport({baseUrl: env.TEXT_SERVICE_URL ?? 'http://localhost:8080',httpVersion:'1.1',interceptors:[(next)=>async(request)=>{request.header.set('Authorization',`Bearer ${await mintToken(userId)}`);return next(request)}]});
 return createClient(PracticeService,transport);
}
