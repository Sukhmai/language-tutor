// A first-time visitor reads the welcome lesson at `/` with no user. The first
// time they act (save a word, ask, shadow, start practice) this creates their
// guest user, whose account already holds a copy of that lesson, and moves the
// reader onto the copy in place: same page, same scroll, same playing video.
//
// Callers `await ensureSession()` before the request that needs a user. For a
// signed-in learner it resolves immediately to null.

import { invalidateAll } from '$app/navigation';
import { page } from '$app/state';
import { m } from '$lib/paraglide/messages.js';
import { toast } from '$lib/toast.svelte';

export type PromotedSession = {
	/** The guest's own thread and text, i.e. the copy of the lesson being read. */
	threadId: string;
	textId: string;
	/** The welcome lesson's id, which the reader was showing until now. */
	replacesTextId: string;
};

// Reader id (lesson) -> its owned copy, so the reader can stay mounted when
// its data flips from one to the other (see readerKeyFor).
const promotedThreads = new Map<string, string>();
let inFlight: Promise<PromotedSession> | null = null;

/** True until the visitor has a user. Read from the root layout's data. */
export function isAnonymous(): boolean {
	return page.data.userId == null;
}

/**
 * Key the reader's content on this instead of the thread id: it is the same
 * before and after a promotion, and different between genuinely different
 * threads, so the transcript isn't torn down mid-interaction.
 */
export function readerKeyFor(threadId: string): string {
	for (const [lesson, own] of promotedThreads) if (own === threadId) return lesson;
	return threadId;
}

/**
 * True while the reader shows a shared lesson the visitor hasn't added yet.
 * The text isn't theirs, so nothing that writes against it can run.
 */
export function isPreview(): boolean {
	return page.data.sharePreview != null;
}

/** Rejected by ensureSession() in a preview; callers already treat any rejection as "abort". */
export class PreviewGateError extends Error {}

export async function ensureSession(): Promise<PromotedSession | null> {
	if (isPreview()) {
		toast.show(m.sharePreviewGate());
		throw new PreviewGateError('shared lesson is a preview');
	}
	if (!isAnonymous()) return null;
	// Two quick actions (or two tabs of intent) must create one user.
	inFlight ??= promote().finally(() => (inFlight = null));
	return inFlight;
}

async function promote(): Promise<PromotedSession> {
	const replacesTextId = (page.data.reader?.text.id as string | undefined) ?? '';
	const replacesThreadId = (page.data.reader?.thread.id as string | undefined) ?? '';
	const response = await fetch('/api/session/start', { method: 'POST' });
	if (!response.ok) throw new Error(`session start failed: ${response.status}`);
	const { threadId, textId } = (await response.json()) as { threadId: string | null; textId: string | null };
	if (!threadId || !textId) throw new Error('session start returned no thread');
	if (replacesThreadId) promotedThreads.set(replacesThreadId, threadId);
	// Re-run the root layout and `/`: the same reader now loads the user's copy.
	await invalidateAll();
	return { threadId, textId, replacesTextId };
}
