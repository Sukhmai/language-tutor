import { create } from '@bufbuild/protobuf';
import { error, fail, redirect } from '@sveltejs/kit';
import { ThreadSchema } from '$lib/gen/thread/v1/thread_pb';
import type { ReaderData } from '$lib/readerData';
import { getSharePreviewClient } from '$lib/server/sharePreviewClient';
import { getThreadClient } from '$lib/server/threadClient';
import { captureServerEvent } from '$lib/server/analytics';
import type { Actions, PageServerLoad } from './$types';

// A shared lesson opens inside the app as a temporary, read-only thread. The
// reader is the same ThreadReader a learner's own thread uses; the text's id is
// `share-<shareId>`, which the audio/timing routes resolve through the public
// share service. Nothing is written until the visitor adds it to their library.
export const load: PageServerLoad = async ({ params, locals, setHeaders }) => {
	// The share id is a capability, so it must not travel in a Referer. The
	// YouTube embed, though, refuses to play (Error 153) when no Referer is sent
	// at all, so send the origin only rather than `no-referrer`.
	setHeaders({ 'cache-control': 'private, no-store', 'referrer-policy': 'strict-origin-when-cross-origin' });
	const preview = await getSharePreviewClient().previewShare({ shareId: params.id }).catch(() => null);
	if (!preview?.text) error(404, 'This share link is unavailable');
	if (!locals.anonymous) {
		captureServerEvent(locals.userId, 'thread share preview viewed', {
			language: preview.language, target_language: preview.targetLanguage, source: preview.source
		});
	}
	const reader: ReaderData = {
		thread: create(ThreadSchema, {
			id: preview.text.id,
			kind: 'text',
			title: preview.title,
			language: preview.language,
			targetLanguage: preview.targetLanguage,
			textId: preview.text.id
		}),
		text: preview.text,
		savedSenses: {},
		excerpts: preview.excerpts ?? null,
		excerptSets: null
	};
	return { reader, sharePreview: { shareId: params.id, title: preview.title } };
};

export const actions: Actions = {
	study: async ({ params, locals }) => {
		let threadId: string;
		try {
			({ threadId } = await getThreadClient(locals.userId).importShare({ shareId: params.id }));
		} catch {
			captureServerEvent(locals.userId, 'thread import failed', {
				language: 'unknown', stage: 'import', source: 'youtube'
			});
			return fail(503, { sharePreviewError: 'Could not add this lesson. Please try again.' });
		}
		redirect(303, `/thread/${threadId}`);
	}
};
