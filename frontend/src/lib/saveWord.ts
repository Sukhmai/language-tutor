// The save/unsave persistence path, lifted verbatim out of HoverToken so the
// mobile sheet inspector (GlossInspector) can share it. Behaviour is identical
// to the old HoverToken.persistToggle: optimistic in-place mutation of the
// passed savedSenses map, mirror into the study registry (a no-op with no
// registered slots, which is what keeps /practice working), POST the form
// action, roll the local write back on failure.
//
// The caller owns its own "saving" guard and any icon animation -- pass
// onOptimistic to hook the moment the local write lands.

import { deserialize } from '$app/forms';
import { invalidate } from '$app/navigation';
import { ensureSession } from '$lib/ensureSession';
import type { Token } from '$lib/gen/text/v1/text_pb';
import { studyReport } from '$lib/studyReport.svelte';
import { vocabularyKey } from '$lib/textReport';

export type ToggleSavedWordArgs = {
	textId: string;
	token: Token;
	/** The live map HoverToken/TextProgress own; mutated by reference. */
	savedSenses: Record<string, string>;
	/** True when the word is currently saved and this call should remove it. */
	wasSaved: boolean;
	/** Fired synchronously right after the optimistic local write. */
	onOptimistic?: () => void;
};

/** Returns true when the server confirmed the change, false when it rolled back. */
export async function toggleSavedWord({
	textId,
	token,
	savedSenses,
	wasSaved,
	onOptimistic
}: ToggleSavedWordArgs): Promise<boolean> {
	// A first-time visitor has no user yet; saving is their first real action.
	// Their account holds a copy of this text under a new id (same token
	// positions), so replay the save against that.
	try {
		const session = await ensureSession();
		if (session) textId = session.textId;
	} catch {
		return false;
	}

	const key = vocabularyKey(token);
	const previousStatus = savedSenses[key];

	if (wasSaved) delete savedSenses[key];
	else savedSenses[key] = 'new';
	studyReport.applySenseStatus(key, wasSaved ? undefined : 'new');
	onOptimistic?.();

	const formData = new FormData();
	formData.set('textId', textId);
	formData.set('tokenPosition', String(token.position));

	try {
		const response = await fetch(wasSaved ? '?/unsaveWord' : '?/saveWord', {
			method: 'POST',
			body: formData
		});
		const result = deserialize(await response.text());
		if (result.type === 'failure' || result.type === 'error') {
			throw new Error('save toggle failed');
		}
		await invalidate('app:dueCount');
		return true;
	} catch {
		if (previousStatus === undefined) delete savedSenses[key];
		else savedSenses[key] = previousStatus;
		studyReport.applySenseStatus(key, previousStatus);
		return false;
	}
}
