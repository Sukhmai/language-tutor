import { fail, type RequestEvent } from '@sveltejs/kit';
import { getVocabClient } from '$lib/server/vocabClient';
import { m } from '$lib/paraglide/messages.js';

export type SaveWordTarget = {
	textId: string;
	tokenPosition: number;
};

// Sized to a video practice set's staged words plus headroom, so one Begin is
// one request. The handler fans out to SaveWord concurrently and reports
// partial failure, so a larger batch costs breadth, not depth.
const maxBulkSaveTargets = 25;

export function parseSaveWordTargets(value: FormDataEntryValue | null): SaveWordTarget[] | null {
	if (typeof value !== 'string') return null;

	try {
		const parsed: unknown = JSON.parse(value);
		if (!Array.isArray(parsed) || parsed.length === 0 || parsed.length > maxBulkSaveTargets) return null;

		const targets: SaveWordTarget[] = [];
		const seen = new Set<string>();
		for (const item of parsed) {
			if (typeof item !== 'object' || item === null) {
				return null;
			}
			const { textId, tokenPosition } = item as Record<string, unknown>;
			if (typeof textId !== 'string' || typeof tokenPosition !== 'number' || !Number.isInteger(tokenPosition)) {
				return null;
			}

			if (textId === '') return null;
			const target: SaveWordTarget = { textId, tokenPosition };
			const key = `${target.textId}:${target.tokenPosition}`;
			if (seen.has(key)) continue;
			seen.add(key);
			targets.push(target);
		}
		return targets.length > 0 ? targets : null;
	} catch {
		return null;
	}
}

/** Shared by every route that renders HoverToken, so `?/saveWord` and
 * `?/unsaveWord` resolve no matter which page the word was clicked on. */
export async function saveWord({ request, locals }: RequestEvent) {
	const form = await request.formData();
	const textId = (form.get('textId') ?? '').toString();
	const tokenPosition = Number(form.get('tokenPosition'));

	if (textId === '' || !Number.isInteger(tokenPosition)) {
		return fail(400, { message: m.saveWordErrorGeneric() });
	}

	const client = getVocabClient(locals.userId);
	try {
		await client.saveWord({ textId, tokenPosition });
	} catch {
		return fail(502, { message: m.saveWordErrorGeneric() });
	}

	return { saved: true };
}

/** Saves each target through SaveWord concurrently; returns the ones that
 * succeeded. */
export async function saveWordTargets(userId: string, targets: SaveWordTarget[]): Promise<SaveWordTarget[]> {
	const client = getVocabClient(userId);
	const results = await Promise.all(
		targets.map(async (target) => {
			try {
				await client.saveWord(target);
				return target;
			} catch {
				return null;
			}
		})
	);
	return results.filter((target): target is SaveWordTarget => target !== null);
}

export async function unsaveWord({ request, locals }: RequestEvent) {
	const form = await request.formData();
	const textId = (form.get('textId') ?? '').toString();
	const tokenPosition = Number(form.get('tokenPosition'));

	if (textId === '' || !Number.isInteger(tokenPosition)) {
		return fail(400, { message: m.saveWordErrorGeneric() });
	}

	const client = getVocabClient(locals.userId);
	try {
		await client.removeWord({ textId, tokenPosition });
	} catch {
		return fail(502, { message: m.saveWordErrorGeneric() });
	}

	return { saved: false };
}

/** Keeps the word saved but resets its learning to a freshly saved word. */
export async function resetWord({ request, locals }: RequestEvent) {
	const form = await request.formData();
	const textId = (form.get('textId') ?? '').toString();
	const tokenPosition = Number(form.get('tokenPosition'));

	if (textId === '' || !Number.isInteger(tokenPosition)) {
		return fail(400, { message: m.saveWordErrorGeneric() });
	}

	try {
		await getVocabClient(locals.userId).resetWord({ textId, tokenPosition });
	} catch {
		return fail(502, { message: m.saveWordErrorGeneric() });
	}

	return { reset: true };
}
