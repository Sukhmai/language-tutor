import { create } from '@bufbuild/protobuf';
import { ThreadSchema } from '$lib/gen/thread/v1/thread_pb';
import type { WelcomeCourse } from '$lib/welcomeChoice';
import type { ReaderData } from '$lib/readerData';
import { getWelcomeClient } from '$lib/server/welcomeClient';

// The lesson is immutable per version and only changes when a new one is
// activated, so a short cache absorbs crawler and first-visit traffic without
// an RPC (and a re-serialized ~200KB payload) per request.
const TTL_MS = 60_000;
const cache = new Map<string, { at: number; reader: ReaderData }>();

/**
 * The reader data for a visitor with no user: the active welcome lesson for
 * their course, shaped like a signed-in learner's thread so the same
 * ThreadReader renders it. Its thread and text share the lesson's id, which
 * is what the anonymous audio/timing endpoints take.
 */
export async function loadWelcomeReader(course: WelcomeCourse): Promise<ReaderData> {
	const key = `${course.language}-${course.targetLanguage}`;
	const hit = cache.get(key);
	if (hit && Date.now() - hit.at < TTL_MS) return hit.reader;

	const lesson = await getWelcomeClient().getWelcomeLesson({
		language: course.language,
		targetLanguage: course.targetLanguage
	});
	if (!lesson.text) throw new Error('GetWelcomeLesson returned no text');
	const reader: ReaderData = {
		thread: create(ThreadSchema, {
			id: lesson.text.id,
			kind: 'text',
			title: lesson.title,
			language: lesson.text.language,
			targetLanguage: lesson.text.targetLanguage,
			textId: lesson.text.id
		}),
		text: lesson.text,
		savedSenses: {},
		excerpts: lesson.excerpts ?? null,
		excerptSets: null
	};
	cache.set(key, { at: Date.now(), reader });
	return reader;
}
