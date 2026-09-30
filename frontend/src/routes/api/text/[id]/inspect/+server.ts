import { error } from '@sveltejs/kit';
import { getPracticeClient } from '$lib/server/practiceClient';
import type { RequestHandler } from './$types';
export const POST: RequestHandler = async ({params,locals,request}) => {
 const body=await request.json().catch(()=>({}));
 if(!Number.isInteger(body.position)||body.position<0)error(400,'Invalid token');
 await getPracticeClient(locals.userId).inspectWord({textId:params.id,tokenPosition:body.position});
 return new Response(null,{status:204});
};
